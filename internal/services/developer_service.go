package services

import (
	"context"
	"fmt"
	"strings"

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
	// review queue. Requires a verified organisation and a move the lifecycle
	// table allows.
	SubmitForReview(ctx context.Context, userID uuid.UUID, propertyID uuid.UUID, req dto.SubmitForReviewRequest) (*dto.PropertyAdminResponse, error)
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

	if _, err := s.propertyRepo.FindOwnedByID(ctx, propertyID, developer.ID); err != nil {
		if repositories.IsErrRecordNotFound(err) {
			return nil, errors.ErrPropertyNotFound
		}
		logger.Error("failed to load developer property", "error", err, "property_id", propertyID)
		return nil, errors.ErrInternalServer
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

// SubmitForReview moves a listing into the review queue.
func (s *developerService) SubmitForReview(ctx context.Context, userID uuid.UUID, propertyID uuid.UUID, req dto.SubmitForReviewRequest) (*dto.PropertyAdminResponse, error) {
	developer, err := s.submitter(ctx, userID)
	if err != nil {
		return nil, err
	}

	property, err := s.propertyRepo.FindOwnedByID(ctx, propertyID, developer.ID)
	if err != nil {
		if repositories.IsErrRecordNotFound(err) {
			return nil, errors.ErrPropertyNotFound
		}
		logger.Error("failed to load property for submission", "error", err, "property_id", propertyID)
		return nil, errors.ErrInternalServer
	}

	// Draft and changes_requested may submit; anything else is refused here
	// rather than by a hand-written status check, so the portal and the review
	// queue cannot disagree about what is reviewable.
	if err := property.ValidateMove(models.PropertyStatusSubmitted); err != nil {
		return nil, errors.NewAppError(err.Error(), "conflict")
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
