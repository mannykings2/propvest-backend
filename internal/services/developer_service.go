package services

import (
	"context"
	"fmt"
	"mime/multipart"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/mannykings2/propvest-backend/internal/dto"
	"github.com/mannykings2/propvest-backend/internal/errors"
	"github.com/mannykings2/propvest-backend/internal/logger"
	"github.com/mannykings2/propvest-backend/internal/models"
	"github.com/mannykings2/propvest-backend/internal/repositories"
)

// DeveloperService is the developer portal's backend: everything it can do is
// scoped to the developer organisation owned by the signed-in account.
//
// OWNERSHIP RULE (the reason this service exists at all): the owner is always
// derived from the authenticated user id. No method accepts a developer id, so
// there is nothing for a request body or path to forge. A listing owned by a
// different developer answers "not found", never "forbidden", because a 403
// would confirm that the listing exists.
type DeveloperService interface {
	// GetProfile returns the organisation owned by this account.
	GetProfile(ctx context.Context, userID uuid.UUID) (*dto.DeveloperProfileResponse, error)

	// ListProperties lists only this developer's listings, in every status
	// (drafts and review states included — that is what the portal manages).
	ListProperties(ctx context.Context, userID uuid.UUID, filter dto.PropertyFilterRequest) (*dto.PropertyListResponse, error)

	// GetProperty returns one listing, only if this developer owns it.
	GetProperty(ctx context.Context, userID uuid.UUID, propertyID uuid.UUID) (*dto.PropertyAdminResponse, error)

	// CreateProperty creates a draft listing owned by this developer.
	// Requires a verified organisation.
	CreateProperty(ctx context.Context, userID uuid.UUID, req dto.CreatePropertyRequest) (*dto.PropertyCreatedResponse, error)

	// SubmitForReview moves a draft (or a listing returned for changes) into the
	// review queue. Requires a verified organisation, a move the lifecycle table
	// allows, and the wizard's three required documents attached.
	SubmitForReview(ctx context.Context, userID uuid.UUID, propertyID uuid.UUID, req dto.SubmitForReviewRequest) (*dto.PropertyAdminResponse, error)

	// UpdateProperty corrects a listing the developer owns while it is still
	// theirs to change: a draft, or one a reviewer sent back for changes.
	UpdateProperty(ctx context.Context, userID uuid.UUID, propertyID uuid.UUID, req dto.DeveloperUpdatePropertyRequest) (*dto.PropertyAdminResponse, error)

	// WithdrawProperty takes a listing out of the review queue by returning it to
	// draft, so it can be corrected without waiting for a reviewer to decide.
	WithdrawProperty(ctx context.Context, userID uuid.UUID, propertyID uuid.UUID) (*dto.PropertyAdminResponse, error)

	// UploadDocument attaches an evidence file to a listing the developer owns,
	// while it is still theirs to change. The document is always private: the
	// platform decides what investors may see.
	UploadDocument(ctx context.Context, userID uuid.UUID, propertyID uuid.UUID, file *multipart.FileHeader, req dto.DeveloperUploadDocumentRequest) (*dto.DocumentUploadedResponse, error)
}

// developerService is the concrete implementation.
type developerService struct {
	developerRepo   repositories.DeveloperRepository
	propertyRepo    repositories.PropertyRepository
	propertyService PropertyService
	userRepo        repositories.UserRepository
	notifier        NotificationService
	db              *gorm.DB
}

// NewDeveloperService creates a new developer service instance.
func NewDeveloperService(
	developerRepo repositories.DeveloperRepository,
	propertyRepo repositories.PropertyRepository,
	propertyService PropertyService,
	userRepo repositories.UserRepository,
	notifier NotificationService,
	db *gorm.DB,
) DeveloperService {
	return &developerService{
		developerRepo:   developerRepo,
		propertyRepo:    propertyRepo,
		propertyService: propertyService,
		userRepo:        userRepo,
		notifier:        notifier,
		db:              db,
	}
}

// organisation resolves the developer that the signed-in account owns.
func (s *developerService) organisation(ctx context.Context, userID uuid.UUID) (*models.Developer, error) {
	developer, err := s.developerRepo.FindByUserID(ctx, userID)
	if err != nil {
		if repositories.IsErrRecordNotFound(err) {
			return nil, errors.WrapError(
				errors.ErrForbidden,
				"no developer organisation is linked to this account",
				"forbidden",
			)
		}
		logger.Error("failed to load developer organisation", "error", err, "user_id", userID)
		return nil, errors.ErrInternalServer
	}
	return developer, nil
}

// submitter resolves the organisation and requires that it may create or
// resubmit listings. Both create and submit go through it, so suspension takes
// effect in one place rather than in each handler.
func (s *developerService) submitter(ctx context.Context, userID uuid.UUID) (*models.Developer, error) {
	developer, err := s.organisation(ctx, userID)
	if err != nil {
		return nil, err
	}
	if !developer.CanSubmitListings() {
		return nil, errors.WrapError(
			errors.ErrForbidden,
			"this organisation is not verified to list properties (verification status: "+developer.VerificationStatus+")",
			"forbidden",
		)
	}
	return developer, nil
}

// ownedProperty loads a listing only when this organisation owns it. A missing
// listing and another partner's listing answer the same way, so the portal
// cannot be used to discover what does not belong to the caller.
func (s *developerService) ownedProperty(ctx context.Context, propertyID, developerID uuid.UUID) (*models.Property, error) {
	property, err := s.propertyRepo.FindOwnedByID(ctx, propertyID, developerID)
	if err != nil {
		if repositories.IsErrRecordNotFound(err) {
			return nil, errors.ErrPropertyNotFound
		}
		logger.Error("failed to load developer property", "error", err, "property_id", propertyID)
		return nil, errors.ErrInternalServer
	}
	return property, nil
}

// GetProfile returns the organisation owned by this account.
func (s *developerService) GetProfile(ctx context.Context, userID uuid.UUID) (*dto.DeveloperProfileResponse, error) {
	developer, err := s.organisation(ctx, userID)
	if err != nil {
		return nil, err
	}
	return dto.ToDeveloperProfileResponse(developer), nil
}

// ListProperties lists only this developer's listings.
func (s *developerService) ListProperties(ctx context.Context, userID uuid.UUID, req dto.PropertyFilterRequest) (*dto.PropertyListResponse, error) {
	developer, err := s.organisation(ctx, userID)
	if err != nil {
		return nil, err
	}

	page, pageSize := normalisePagination(req.Page, req.PageSize)

	filter := repositories.PropertyFilter{
		Search:       req.Search,
		PropertyType: req.PropertyType,
		City:         req.City,
		State:        req.State,
		Status:       req.Status,
		Page:         page,
		PageSize:     pageSize,
		SortBy:       req.SortBy,
		SortOrder:    req.SortOrder,
		// The owner sees every status of their own listings; DeveloperID is what
		// keeps that from meaning "every listing on the platform".
		IsAdmin:     true,
		DeveloperID: &developer.ID,
	}

	properties, total, err := s.propertyRepo.List(ctx, filter)
	if err != nil {
		logger.Error("failed to list developer properties", "error", err, "developer_id", developer.ID)
		return nil, errors.ErrInternalServer
	}

	list := make([]dto.PropertyListItemResponse, len(properties))
	for i, property := range properties {
		list[i] = dto.ToPropertyListItemResponse(property)
	}

	return &dto.PropertyListResponse{
		Properties: list,
		Pagination: dto.BuildPaginationMetadata(page, pageSize, total),
	}, nil
}

// GetProperty returns one listing, only if this developer owns it.
func (s *developerService) GetProperty(ctx context.Context, userID uuid.UUID, propertyID uuid.UUID) (*dto.PropertyAdminResponse, error) {
	developer, err := s.organisation(ctx, userID)
	if err != nil {
		return nil, err
	}

	if _, err := s.ownedProperty(ctx, propertyID, developer.ID); err != nil {
		return nil, err
	}

	// The full detail view (images, documents, status history) is correct for the
	// owner too: the history is how a developer reads the reviewer's reason.
	return s.propertyService.GetAdminProperty(ctx, propertyID)
}

// CreateProperty creates a draft listing owned by this developer.
func (s *developerService) CreateProperty(ctx context.Context, userID uuid.UUID, req dto.CreatePropertyRequest) (*dto.PropertyCreatedResponse, error) {
	developer, err := s.submitter(ctx, userID)
	if err != nil {
		return nil, err
	}

	created, err := s.propertyService.CreatePropertyForOwner(ctx, userID, &developer.ID, req)
	if err != nil {
		return nil, err
	}

	logger.Info("developer property created", "property_id", created.ID, "developer_id", developer.ID)
	return created, nil
}

// requiredDocuments are the wizard's three mandatory uploads. They are the
// evidence a reviewer cannot decide without, so submit names whatever is
// missing instead of sending the listing into a queue that can only refuse it.
var requiredDocuments = []struct{ Type, Label string }{
	{Type: "title_document", Label: "title document"},
	{Type: "survey_plan", Label: "survey plan"},
	{Type: "building_approval", Label: "building approval"},
}

// missingRequiredDocuments returns the labels of the required uploads this
// listing does not have yet, in the order the wizard asks for them.
func (s *developerService) missingRequiredDocuments(ctx context.Context, propertyID uuid.UUID) ([]string, error) {
	uploaded, err := s.propertyService.DocumentTypes(ctx, propertyID)
	if err != nil {
		return nil, err
	}

	have := make(map[string]bool, len(uploaded))
	for _, documentType := range uploaded {
		have[documentType] = true
	}

	var missing []string
	for _, required := range requiredDocuments {
		if !have[required.Type] {
			missing = append(missing, required.Label)
		}
	}
	return missing, nil
}

// SubmitForReview moves a listing into the review queue.
func (s *developerService) SubmitForReview(ctx context.Context, userID uuid.UUID, propertyID uuid.UUID, req dto.SubmitForReviewRequest) (*dto.PropertyAdminResponse, error) {
	developer, err := s.submitter(ctx, userID)
	if err != nil {
		return nil, err
	}

	property, err := s.ownedProperty(ctx, propertyID, developer.ID)
	if err != nil {
		return nil, err
	}

	// Draft and changes_requested may submit; anything else is refused here
	// rather than by a hand-written status check, so the portal and the review
	// queue cannot disagree about what is reviewable.
	if err := property.ValidateMove(models.PropertyStatusSubmitted); err != nil {
		return nil, errors.NewAppError(err.Error(), "conflict")
	}

	// The wizard's three documents are what the reviewer decides on; accepting a
	// submission without them would spend a review cycle to say so.
	missing, err := s.missingRequiredDocuments(ctx, propertyID)
	if err != nil {
		return nil, err
	}
	if len(missing) > 0 {
		return nil, errors.WrapError(
			errors.ErrValidationFailed,
			"cannot submit for review: missing required documents: "+strings.Join(missing, ", "),
			"validation_error",
		)
	}

	fromStatus := property.Status
	reason := "Developer submitted listing for review"
	if note := strings.TrimSpace(req.Note); note != "" {
		reason = note
	}

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.propertyRepo.UpdateStatus(ctx, propertyID, fromStatus, models.PropertyStatusSubmitted, tx); err != nil {
			return err
		}
		return tx.Create(&models.PropertyStatusHistory{
			PropertyID: propertyID,
			FromStatus: statusHistoryString(fromStatus),
			ToStatus:   models.PropertyStatusSubmitted,
			ChangedBy:  &userID,
			Reason:     statusHistoryString(reason),
		}).Error
	})
	if err != nil {
		// The WHERE clause pins the status we read, so a concurrent change (an
		// admin approving, say) surfaces here instead of overwriting it.
		if repositories.IsErrRecordNotFound(err) {
			return nil, errors.NewAppError(
				"this listing changed while you were submitting it; reload and try again",
				"conflict",
			)
		}
		logger.Error("failed to submit property for review", "error", err, "property_id", propertyID)
		return nil, errors.ErrInternalServer
	}

	// The submission is committed; the queue now has to hear about it, or it
	// fills silently until someone happens to open the admin portal.
	s.notifyReviewQueue(ctx, property, developer, req.Note)

	logger.Info("property submitted for review", "property_id", propertyID, "developer_id", developer.ID)
	return s.propertyService.GetAdminProperty(ctx, propertyID)
}

// notifyReviewQueue tells every admin that a listing is now waiting on them.
// note is the developer's own submit note, not the status-history reason, so
// the internal placeholder never reaches an admin's inbox.
// It runs after the submission has committed and never fails the request: the
// listing is already in the queue, and losing the nudge must not make the
// partner think their submit failed.
func (s *developerService) notifyReviewQueue(ctx context.Context, property *models.Property, developer *models.Developer, note string) {
	if s.notifier == nil || s.userRepo == nil {
		return
	}

	adminIDs, err := s.userRepo.ListIDsByRoles(ctx, []string{"admin", "super_admin"})
	if err != nil {
		logger.Error("could not load admins to notify about a submitted listing",
			"error", err, "property_id", property.ID)
		return
	}

	body := fmt.Sprintf("%s submitted a listing for review.", developer.OrganizationName)
	if note = strings.TrimSpace(note); note != "" {
		body += " Note: " + note
	}
	metadata := map[string]any{
		"property_id":  property.ID.String(),
		"developer_id": developer.ID.String(),
		"status":       models.PropertyStatusSubmitted,
	}

	for _, adminID := range adminIDs {
		s.notifier.Notify(ctx, adminID, models.NotificationPropertySubmitted,
			"Listing submitted for review: "+property.Title, body, metadata)
	}
}

// UpdateProperty corrects a listing the developer owns.
//
// Editing deliberately does not require a verified organisation: fixing a
// listing a reviewer sent back is harmless, and resubmitting it is where
// verification is enforced. It does require the listing to still be the
// developer's to change.
func (s *developerService) UpdateProperty(ctx context.Context, userID uuid.UUID, propertyID uuid.UUID, req dto.DeveloperUpdatePropertyRequest) (*dto.PropertyAdminResponse, error) {
	developer, err := s.organisation(ctx, userID)
	if err != nil {
		return nil, err
	}

	property, err := s.ownedProperty(ctx, propertyID, developer.ID)
	if err != nil {
		return nil, err
	}

	// A submitted or reviewing listing is frozen: the reviewer has to decide on
	// the version that was sent. Sent back or still a draft, it is theirs again.
	if !property.CanEditDetails() {
		return nil, errors.NewAppError(
			"a listing can only be edited while it is a draft or was returned for changes (status: "+property.Status+")",
			"conflict",
		)
	}

	update := req.ToUpdatePropertyRequest()
	if err := validateListingEdit(property, update); err != nil {
		return nil, err
	}

	result, err := s.propertyService.UpdateProperty(ctx, userID, propertyID, *update)
	if err != nil {
		return nil, err
	}

	logger.Info("developer property updated", "property_id", propertyID, "developer_id", developer.ID)
	return result, nil
}

// WithdrawProperty returns a queued (or changes-requested) listing to draft.
//
// The lifecycle table is the only judge of whether a move is a withdrawal —
// draft is reachable from submitted, changes_requested and rejected, and from
// nothing else — so the portal cannot invent a way out of an approved listing.
func (s *developerService) WithdrawProperty(ctx context.Context, userID uuid.UUID, propertyID uuid.UUID) (*dto.PropertyAdminResponse, error) {
	developer, err := s.organisation(ctx, userID)
	if err != nil {
		return nil, err
	}

	property, err := s.ownedProperty(ctx, propertyID, developer.ID)
	if err != nil {
		return nil, err
	}

	if err := property.ValidateMove(models.PropertyStatusDraft); err != nil {
		return nil, errors.NewAppError(err.Error(), "conflict")
	}

	fromStatus := property.Status
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := s.propertyRepo.UpdateStatus(ctx, propertyID, fromStatus, models.PropertyStatusDraft, tx); err != nil {
			return err
		}
		return tx.Create(&models.PropertyStatusHistory{
			PropertyID: propertyID,
			FromStatus: statusHistoryString(fromStatus),
			ToStatus:   models.PropertyStatusDraft,
			ChangedBy:  &userID,
			Reason:     statusHistoryString("Developer withdrew the listing from review"),
		}).Error
	})
	if err != nil {
		if repositories.IsErrRecordNotFound(err) {
			return nil, errors.NewAppError(
				"this listing changed while you were withdrawing it; reload and try again",
				"conflict",
			)
		}
		logger.Error("failed to withdraw property", "error", err, "property_id", propertyID)
		return nil, errors.ErrInternalServer
	}

	logger.Info("property withdrawn from review", "property_id", propertyID, "developer_id", developer.ID)
	return s.propertyService.GetAdminProperty(ctx, propertyID)
}

// UploadDocument attaches an evidence file to a listing this developer owns.
//
// The same rule as an edit applies: the reviewer decides on the version that was
// sent, so evidence may be added while the listing is a draft or was sent back,
// and not while it sits in the queue. The document is forced private — the
// wizard collects title, survey plan and building approval as support for a
// review, not for publication — and the request has no is_public field to argue
// with, because visibility is an admin decision like the platform flags.
func (s *developerService) UploadDocument(ctx context.Context, userID uuid.UUID, propertyID uuid.UUID, file *multipart.FileHeader, req dto.DeveloperUploadDocumentRequest) (*dto.DocumentUploadedResponse, error) {
	developer, err := s.organisation(ctx, userID)
	if err != nil {
		return nil, err
	}

	property, err := s.ownedProperty(ctx, propertyID, developer.ID)
	if err != nil {
		return nil, err
	}

	if !property.CanEditDetails() {
		return nil, errors.NewAppError(
			"documents can only be added while the listing is a draft or was returned for changes (status: "+property.Status+")",
			"conflict",
		)
	}

	// The shared upload path owns file validation, the Cloudinary call and the
	// row itself; only the organisation and the state check are the portal's.
	result, err := s.propertyService.UploadDocument(ctx, userID, propertyID, file, dto.UploadDocumentRequest{
		DocumentType: req.DocumentType,
		Title:        req.Title,
	})
	if err != nil {
		return nil, err
	}

	logger.Info("developer document uploaded", "property_id", propertyID, "developer_id", developer.ID, "document_id", result.DocumentID)
	return result, nil
}

// validateListingEdit re-checks the invariants the create path enforces, on the
// values the listing will hold after the patch. The admin PATCH predates them;
// without this a correction could save a listing whose numbers cannot add up —
// and review would reject it on sight for a reason nobody recorded.
//
// Only the rules nothing downstream enforces are repeated here. The shared
// update path parses both dates before it writes, so a malformed date is still
// its error; this only has to compare the two.
func validateListingEdit(property *models.Property, req *dto.UpdatePropertyRequest) error {
	invalid := func(message string) error {
		return errors.WrapError(errors.ErrValidationFailed, message, "validation_error")
	}

	target := valueOr(req.TargetAmount, property.TargetAmount)
	unitPrice := valueOr(req.UnitPrice, property.UnitPrice)
	totalUnits := valueOr(req.TotalUnits, property.TotalUnits)
	minimum := valueOr(req.MinimumInvestment, property.MinimumInvestment)

	if unitPrice*totalUnits != target {
		return invalid("target_amount must equal unit_price × total_units")
	}
	if minimum > target {
		return invalid("minimum_investment cannot exceed target_amount")
	}

	launch, maturity := property.LaunchDate, property.ExpectedCompletionDate
	if req.LaunchDate != nil {
		if parsed, err := time.Parse("2006-01-02", *req.LaunchDate); err == nil {
			launch = &parsed
		}
	}
	if req.MaturityDate != nil {
		if parsed, err := time.Parse("2006-01-02", *req.MaturityDate); err == nil {
			maturity = &parsed
		}
	}
	if launch != nil && maturity != nil && !maturity.After(*launch) {
		return invalid("maturity_date must be after launch_date")
	}

	return nil
}

// valueOr returns the patch value when the request set it, else the value the
// listing already holds.
func valueOr[T any](patch *T, current T) T {
	if patch != nil {
		return *patch
	}
	return current
}
