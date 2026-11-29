package services

import (
	"context"
	stderrors "errors"
	"fmt"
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

// reviewDecisionTargets maps the API's decision words to lifecycle statuses.
// The words are the review queue's vocabulary; the statuses are the lifecycle's.
var reviewDecisionTargets = map[string]string{
	"approve":         models.PropertyStatusApproved,
	"request_changes": models.PropertyStatusChangesRequested,
	"reject":          models.PropertyStatusRejected,
}

// ReviewService is the admin side of the developer programme: verifying the
// organisations, attaching listings to the developer that owns them, and
// deciding on the listings that developers submit.
//
// Every state change here writes one audit row and, where it moves a listing,
// one status-history row — in the same transaction as the change. An approval
// that cannot be traced to a reviewer and a reason is not an approval we can
// defend.
type ReviewService interface {
	// ListDevelopers is the verification queue.
	ListDevelopers(ctx context.Context, filter dto.DeveloperFilterRequest) (*dto.DeveloperListResponse, error)

	// GetDeveloper returns one organisation with the reviewer's notes.
	GetDeveloper(ctx context.Context, developerID uuid.UUID) (*dto.DeveloperAdminResponse, error)

	// SetDeveloperVerification approves, suspends or rejects an organisation.
	// Approval records who verified it and when; suspension and rejection leave
	// that history intact and take the organisation's ability to list away
	// (CanSubmitListings is derived, so nothing else has to be updated).
	SetDeveloperVerification(ctx context.Context, adminID uuid.UUID, developerID uuid.UUID, req dto.DeveloperVerificationRequest) (*dto.DeveloperAdminResponse, error)

	// ReviewListing decides a submitted (or in-review) listing.
	ReviewListing(ctx context.Context, adminID uuid.UUID, propertyID uuid.UUID, req dto.ReviewDecisionRequest) (*dto.PropertyAdminResponse, error)

	// AssignOwner sets or clears the developer that owns a listing.
	AssignOwner(ctx context.Context, adminID uuid.UUID, propertyID uuid.UUID, developerID *uuid.UUID) (*dto.PropertyAdminResponse, error)
}

// reviewService is the concrete implementation.
type reviewService struct {
	developerRepo   repositories.DeveloperRepository
	propertyRepo    repositories.PropertyRepository
	propertyService PropertyService
	notifier        NotificationService
	auditService    AuditService
	db              *gorm.DB
}

// NewReviewService creates a new review service instance.
func NewReviewService(
	developerRepo repositories.DeveloperRepository,
	propertyRepo repositories.PropertyRepository,
	propertyService PropertyService,
	notifier NotificationService,
	auditService AuditService,
	db *gorm.DB,
) ReviewService {
	return &reviewService{
		developerRepo:   developerRepo,
		propertyRepo:    propertyRepo,
		propertyService: propertyService,
		notifier:        notifier,
		auditService:    auditService,
		db:              db,
	}
}

// ListDevelopers is the verification queue.
func (s *reviewService) ListDevelopers(ctx context.Context, req dto.DeveloperFilterRequest) (*dto.DeveloperListResponse, error) {
	page, pageSize := normalisePagination(req.Page, req.PageSize)

	developers, total, err := s.developerRepo.List(ctx, repositories.DeveloperFilter{
		Status:   req.Status,
		Search:   req.Search,
		Page:     page,
		PageSize: pageSize,
	})
	if err != nil {
		logger.Error("failed to list developers", "error", err, "status", req.Status)
		return nil, errors.ErrInternalServer
	}

	list := make([]*dto.DeveloperAdminResponse, len(developers))
	for i, developer := range developers {
		list[i] = dto.ToDeveloperAdminResponse(developer)
	}

	return &dto.DeveloperListResponse{
		Developers: list,
		Pagination: dto.BuildPaginationMetadata(page, pageSize, total),
	}, nil
}

// GetDeveloper returns one organisation with the reviewer's notes.
func (s *reviewService) GetDeveloper(ctx context.Context, developerID uuid.UUID) (*dto.DeveloperAdminResponse, error) {
	developer, err := s.developerRepo.FindByID(ctx, developerID)
	if err != nil {
		if repositories.IsErrRecordNotFound(err) {
			return nil, errors.NewAppError("developer not found", "not_found")
		}
		logger.Error("failed to load developer", "error", err, "developer_id", developerID)
		return nil, errors.ErrInternalServer
	}
	return dto.ToDeveloperAdminResponse(developer), nil
}

// SetDeveloperVerification approves, suspends or rejects an organisation.
func (s *reviewService) SetDeveloperVerification(ctx context.Context, adminID uuid.UUID, developerID uuid.UUID, req dto.DeveloperVerificationRequest) (*dto.DeveloperAdminResponse, error) {
	if !models.IsValidDeveloperVerificationStatus(req.Decision) {
		return nil, errors.WrapError(errors.ErrValidationFailed, "unknown verification decision", "validation_error")
	}

	developer, err := s.developerRepo.FindByID(ctx, developerID)
	if err != nil {
		if repositories.IsErrRecordNotFound(err) {
			return nil, errors.NewAppError("developer not found", "not_found")
		}
		logger.Error("failed to load developer", "error", err, "developer_id", developerID)
		return nil, errors.ErrInternalServer
	}

	previous := developer.VerificationStatus
	notes := strings.TrimSpace(req.Notes)

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		developer.VerificationStatus = req.Decision
		if notes != "" {
			developer.Notes = &notes
		}
		if req.Decision == models.DeveloperVerificationVerified {
			now := time.Now()
			developer.VerifiedAt = &now
			developer.VerifiedBy = &adminID
		}
		if err := s.developerRepo.Update(ctx, developer, tx); err != nil {
			return err
		}
		return s.auditService.Record(ctx, tx, AuditEvent{
			ActorID:         &adminID,
			ActorType:       models.AuditActorTypeAdmin,
			Action:          "developer.verification_changed",
			Description:     fmt.Sprintf("Developer %s: %s -> %s", developer.OrganizationName, previous, req.Decision),
			TargetType:      "developer",
			TargetID:        &developer.ID,
			OldValues:       map[string]interface{}{"verification_status": previous},
			NewValues:       map[string]interface{}{"verification_status": req.Decision},
			Reason:          notes,
			RequestMetadata: RequestMetadataFromContext(ctx),
		})
	})
	if err != nil {
		logger.Error("failed to set developer verification", "error", err, "developer_id", developerID)
		return nil, errors.ErrInternalServer
	}

	// After the commit: a rolled-back decision must not notify anyone.
	s.notifyVerificationResult(ctx, developer, req.Decision, notes)

	logger.Info("developer verification changed",
		"developer_id", developerID, "from", previous, "to", req.Decision, "admin_id", adminID)
	return dto.ToDeveloperAdminResponse(developer), nil
}

// ReviewListing decides a listing under review.
//
// A listing that is still `submitted` is first taken up into `in_review` in the
// same transaction, so the audit trail reads "taken up for review" then the
// decision instead of pretending the review happened instantly. The lifecycle
// table stays strict: submitted does not jump to approved.
func (s *reviewService) ReviewListing(ctx context.Context, adminID uuid.UUID, propertyID uuid.UUID, req dto.ReviewDecisionRequest) (*dto.PropertyAdminResponse, error) {
	target, ok := reviewDecisionTargets[req.Decision]
	if !ok {
		return nil, errors.WrapError(errors.ErrValidationFailed, "unknown review decision", "validation_error")
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		return nil, errors.WrapError(errors.ErrValidationFailed, "a reason is required for a review decision", "validation_error")
	}

	property, err := s.propertyRepo.FindByID(ctx, propertyID)
	if err != nil {
		if repositories.IsErrRecordNotFound(err) {
			return nil, errors.ErrPropertyNotFound
		}
		logger.Error("failed to load property for review", "error", err, "property_id", propertyID)
		return nil, errors.ErrInternalServer
	}

	fromStatus := property.Status
	if fromStatus != models.PropertyStatusSubmitted && fromStatus != models.PropertyStatusInReview {
		return nil, errors.NewAppError(
			fmt.Sprintf("only a submitted or in-review listing can be decided on (status: %s)", fromStatus),
			"conflict",
		)
	}

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if fromStatus == models.PropertyStatusSubmitted {
			if err := s.move(ctx, tx, property, models.PropertyStatusInReview, adminID, "Taken up for review"); err != nil {
				return err
			}
		}
		if err := property.ValidateMove(target); err != nil {
			return errors.NewAppError(err.Error(), "conflict")
		}
		if err := s.move(ctx, tx, property, target, adminID, reason); err != nil {
			return err
		}
		return s.auditService.Record(ctx, tx, AuditEvent{
			ActorID:         &adminID,
			ActorType:       models.AuditActorTypeAdmin,
			Action:          "property.review_" + req.Decision,
			Description:     fmt.Sprintf("Listing %s (%s) reviewed: %s", property.Slug, property.ID, req.Decision),
			TargetType:      "property",
			TargetID:        &property.ID,
			OldValues:       map[string]interface{}{"status": fromStatus},
			NewValues:       map[string]interface{}{"status": target},
			Reason:          reason,
			RequestMetadata: RequestMetadataFromContext(ctx),
		})
	})
	if err != nil {
		var appErr *errors.AppError
		if stderrors.As(err, &appErr) {
			return nil, appErr
		}
		// UpdateStatus pins the status it read, so losing that race means
		// somebody else decided first.
		if repositories.IsErrRecordNotFound(err) {
			return nil, errors.NewAppError(
				"this listing changed while you were deciding; reload and try again",
				"conflict",
			)
		}
		logger.Error("failed to record review decision", "error", err, "property_id", propertyID)
		return nil, errors.ErrInternalServer
	}

	// After the commit, and only for a listing somebody owns.
	s.notifyReviewDecision(ctx, property, req.Decision, reason)

	logger.Info("listing reviewed",
		"property_id", propertyID, "decision", req.Decision, "status", target, "admin_id", adminID)
	return s.propertyService.GetAdminProperty(ctx, propertyID)
}

// AssignOwner sets or clears the developer that owns a listing.
//
// Only a verified organisation may own listings: putting a suspended partner's
// name on a live listing would let a listing be published by an organisation
// the platform has already stopped. Clearing ownership (nil) is always allowed
// and hands the listing back to the platform.
func (s *reviewService) AssignOwner(ctx context.Context, adminID uuid.UUID, propertyID uuid.UUID, developerID *uuid.UUID) (*dto.PropertyAdminResponse, error) {
	property, err := s.propertyRepo.FindByID(ctx, propertyID)
	if err != nil {
		if repositories.IsErrRecordNotFound(err) {
			return nil, errors.ErrPropertyNotFound
		}
		logger.Error("failed to load property for owner assignment", "error", err, "property_id", propertyID)
		return nil, errors.ErrInternalServer
	}

	var developer *models.Developer
	if developerID != nil {
		developer, err = s.developerRepo.FindByID(ctx, *developerID)
		if err != nil {
			if repositories.IsErrRecordNotFound(err) {
				return nil, errors.NewAppError("developer not found", "not_found")
			}
			logger.Error("failed to load developer for ownership", "error", err, "developer_id", *developerID)
			return nil, errors.ErrInternalServer
		}
		if !developer.CanSubmitListings() {
			return nil, errors.WrapError(
				errors.ErrValidationFailed,
				"only a verified developer can own listings (status: "+developer.VerificationStatus+")",
				"validation_error",
			)
		}
	}

	previous := property.DeveloperID
	if sameOwner(previous, developerID) {
		// Idempotent: nothing to change, nothing to audit.
		return s.propertyService.GetAdminProperty(ctx, propertyID)
	}

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		property.DeveloperID = developerID
		if err := s.propertyRepo.Update(ctx, property, tx); err != nil {
			return err
		}
		return s.auditService.Record(ctx, tx, AuditEvent{
			ActorID:         &adminID,
			ActorType:       models.AuditActorTypeAdmin,
			Action:          "property.owner_assigned",
			Description:     fmt.Sprintf("Listing %s (%s) owner changed", property.Slug, property.ID),
			TargetType:      "property",
			TargetID:        &property.ID,
			OldValues:       map[string]interface{}{"developer_id": ownerValue(previous)},
			NewValues:       map[string]interface{}{"developer_id": ownerValue(developerID)},
			RequestMetadata: RequestMetadataFromContext(ctx),
		})
	})
	if err != nil {
		logger.Error("failed to assign listing owner", "error", err, "property_id", propertyID)
		return nil, errors.ErrInternalServer
	}

	logger.Info("listing owner assigned",
		"property_id", propertyID, "developer_id", ownerValue(developerID), "admin_id", adminID)
	return s.propertyService.GetAdminProperty(ctx, propertyID)
}

// notifyVerificationResult tells the partner what was decided and why.
//
// The reviewer's note travels in the body: for a suspension or rejection it is
// the only explanation the developer gets, and a decision without one is the
// kind of silence that turns into a support ticket.
func (s *reviewService) notifyVerificationResult(ctx context.Context, developer *models.Developer, decision, notes string) {
	if s.notifier == nil {
		return
	}

	var title, body string
	switch decision {
	case models.DeveloperVerificationVerified:
		title = "Your organisation is verified"
		body = fmt.Sprintf("%s can now create and submit listings on PropVest.", developer.OrganizationName)
	case models.DeveloperVerificationSuspended:
		title = "Your organisation has been suspended"
		body = fmt.Sprintf("%s cannot create or submit listings until the suspension is lifted.", developer.OrganizationName)
	case models.DeveloperVerificationRejected:
		title = "Your verification was not approved"
		body = fmt.Sprintf("PropVest could not verify %s, so this account cannot list properties.", developer.OrganizationName)
	default:
		return
	}
	if notes != "" {
		body += " Reviewer note: " + notes
	}

	// The type is the same for all three decisions, so the decision itself is
	// what the portal switches its icon and deep-link on.
	s.notifier.Notify(ctx, developer.UserID, models.NotificationDeveloperVerification, title, body, map[string]any{
		"developer_id": developer.ID.String(),
		"decision":     decision,
	})
}

// notifyReviewDecision tells the owner what the reviewer decided, with the
// reason attached — the in-app copy is the fastest read of the feedback, and
// the listing's status history remains the permanent record.
func (s *reviewService) notifyReviewDecision(ctx context.Context, property *models.Property, decision, reason string) {
	if s.notifier == nil || property.DeveloperID == nil {
		// Platform-owned listing: nobody to notify.
		return
	}

	developer, err := s.developerRepo.FindByID(ctx, *property.DeveloperID)
	if err != nil {
		// The decision is already committed; a missing owner row must not turn a
		// successful review into a failed request.
		logger.Error("could not notify developer of review decision",
			"error", err, "property_id", property.ID, "developer_id", *property.DeveloperID)
		return
	}

	var nType, title string
	switch decision {
	case "approve":
		nType, title = models.NotificationPropertyApproved, "Listing approved: "+property.Title
	case "request_changes":
		nType, title = models.NotificationPropertyUpdate, "Changes requested: "+property.Title
	case "reject":
		nType, title = models.NotificationPropertyRejected, "Listing rejected: "+property.Title
	default:
		return
	}

	// The decision and the new status are one-to-one (approve → approved), so
	// the status is the single machine-readable fact worth carrying.
	s.notifier.Notify(ctx, developer.UserID, nType, title, reason, map[string]any{
		"property_id":  property.ID.String(),
		"developer_id": developer.ID.String(),
		"status":       property.Status,
	})
}

// move applies one lifecycle step and records it. It keeps the in-memory
// property in step with the database so the next ValidateMove sees the truth.
func (s *reviewService) move(ctx context.Context, tx *gorm.DB, property *models.Property, to string, adminID uuid.UUID, reason string) error {
	from := property.Status
	if err := s.propertyRepo.UpdateStatus(ctx, property.ID, from, to, tx); err != nil {
		return err
	}
	if err := tx.Create(&models.PropertyStatusHistory{
		PropertyID: property.ID,
		FromStatus: statusHistoryString(from),
		ToStatus:   to,
		ChangedBy:  &adminID,
		Reason:     statusHistoryString(reason),
	}).Error; err != nil {
		return err
	}
	property.Status = to
	return nil
}

// sameOwner reports whether two ownership values point at the same developer.
func sameOwner(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// ownerValue renders an owner for an audit snapshot: a uuid or nil.
func ownerValue(id *uuid.UUID) interface{} {
	if id == nil {
		return nil
	}
	return id.String()
}
