package services

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"github.com/mannykings2/propvest-backend/internal/dto"
	apperrors "github.com/mannykings2/propvest-backend/internal/errors"
	"github.com/mannykings2/propvest-backend/internal/models"
	"github.com/mannykings2/propvest-backend/internal/repositories"
)

// The review queue is where a submitted listing either becomes publishable or
// goes back to its developer. These tests pin the parts that matter:
//
//	submitted → approve passes through in_review (two history rows, one reason)
//	a decision outside the review lane is a 409, not a silent status write
//	verification records who decided and when, and audit rows are written
//	only a verified organisation can be given a listing

// ─── fakes ─────────────────────────────────────────────────────────────────

type recordingAudit struct {
	AuditService
	events []AuditEvent
}

func (a *recordingAudit) Record(_ context.Context, _ *gorm.DB, event AuditEvent) error {
	a.events = append(a.events, event)
	return nil
}

type reviewDeveloperRepo struct {
	repositories.DeveloperRepository
	byID map[uuid.UUID]*models.Developer
}

func (r *reviewDeveloperRepo) FindByID(_ context.Context, id uuid.UUID) (*models.Developer, error) {
	developer, ok := r.byID[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	return developer, nil
}

func (r *reviewDeveloperRepo) Update(_ context.Context, _ *models.Developer, _ *gorm.DB) error {
	return nil // the map holds the same pointer
}

type reviewPropertyRepo struct {
	repositories.PropertyRepository
	byID         map[uuid.UUID]*models.Property
	statusWrites []string
}

func (r *reviewPropertyRepo) FindByID(_ context.Context, id uuid.UUID) (*models.Property, error) {
	property, ok := r.byID[id]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	return property, nil
}

func (r *reviewPropertyRepo) UpdateStatus(_ context.Context, id uuid.UUID, expectedFrom, newTo string, _ *gorm.DB) error {
	property, ok := r.byID[id]
	if !ok || property.Status != expectedFrom {
		return gorm.ErrRecordNotFound
	}
	property.Status = newTo
	r.statusWrites = append(r.statusWrites, expectedFrom+"→"+newTo)
	return nil
}

func (r *reviewPropertyRepo) Update(_ context.Context, _ *models.Property, _ *gorm.DB) error {
	return nil
}

type reviewPropertyService struct{ PropertyService }

func (reviewPropertyService) GetAdminProperty(_ context.Context, _ uuid.UUID) (*dto.PropertyAdminResponse, error) {
	return &dto.PropertyAdminResponse{}, nil
}

type notificationCall struct {
	userID   uuid.UUID
	nType    string
	title    string
	body     string
	metadata map[string]any
}

type recordingNotifier struct {
	NotificationService
	calls []notificationCall
}

func (n *recordingNotifier) Notify(_ context.Context, userID uuid.UUID, nType, title, body string, metadata map[string]any) {
	n.calls = append(n.calls, notificationCall{userID: userID, nType: nType, title: title, body: body, metadata: metadata})
}

// ─── harness ───────────────────────────────────────────────────────────────

func newReviewHarness(t *testing.T) (ReviewService, *reviewDeveloperRepo, *reviewPropertyRepo, *recordingAudit, *recordingNotifier, *gorm.DB) {
	t.Helper()

	dsn := "file:" + uuid.NewString() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	if err != nil {
		t.Fatalf("open in-memory db: %v", err)
	}
	if err := db.Exec(`CREATE TABLE property_status_history (
		id TEXT, property_id TEXT, from_status TEXT, to_status TEXT,
		changed_by TEXT, reason TEXT, created_at DATETIME)`).Error; err != nil {
		t.Fatalf("create history table: %v", err)
	}

	developerRepo := &reviewDeveloperRepo{byID: map[uuid.UUID]*models.Developer{}}
	propertyRepo := &reviewPropertyRepo{byID: map[uuid.UUID]*models.Property{}}
	audit := &recordingAudit{}
	notifier := &recordingNotifier{}

	service := NewReviewService(developerRepo, propertyRepo, reviewPropertyService{}, notifier, audit, db)
	return service, developerRepo, propertyRepo, audit, notifier, db
}

func verifiedDeveloper(repo *reviewDeveloperRepo, status string) *models.Developer {
	developer := &models.Developer{
		ID:                 uuid.New(),
		UserID:             uuid.New(),
		OrganizationName:   "Harness Estates",
		ContactEmail:       "harness@example.test",
		Country:            "Nigeria",
		VerificationStatus: status,
	}
	repo.byID[developer.ID] = developer
	return developer
}

func reviewableProperty(repo *reviewPropertyRepo, owner *uuid.UUID, status string) *models.Property {
	property := &models.Property{
		ID:          uuid.New(),
		Title:       "Harness Court",
		Slug:        "harness-court-" + uuid.NewString()[:8],
		Status:      status,
		DeveloperID: owner,
	}
	repo.byID[property.ID] = property
	return property
}

// ─── tests ─────────────────────────────────────────────────────────────────

func TestReviewServiceApprovePassesThroughInReview(t *testing.T) {
	service, developerRepo, propertyRepo, audit, notifier, db := newReviewHarness(t)
	ctx := context.Background()

	developer := verifiedDeveloper(developerRepo, models.DeveloperVerificationVerified)
	property := reviewableProperty(propertyRepo, &developer.ID, models.PropertyStatusSubmitted)
	adminID := uuid.New()

	if _, err := service.ReviewListing(ctx, adminID, property.ID, dto.ReviewDecisionRequest{
		Decision: "approve",
		Reason:   "Title documents and valuation match the submitted figures",
	}); err != nil {
		t.Fatalf("approve: %v", err)
	}

	if got := propertyRepo.byID[property.ID].Status; got != models.PropertyStatusApproved {
		t.Fatalf("status = %q, want approved", got)
	}
	want := []string{"submitted→in_review", "in_review→approved"}
	if len(propertyRepo.statusWrites) != len(want) {
		t.Fatalf("moves = %v, want %v", propertyRepo.statusWrites, want)
	}
	for i, move := range want {
		if propertyRepo.statusWrites[i] != move {
			t.Fatalf("moves = %v, want %v", propertyRepo.statusWrites, want)
		}
	}

	var rows []models.PropertyStatusHistory
	if err := db.Where("property_id = ?", property.ID).Order("created_at").Find(&rows).Error; err != nil {
		t.Fatalf("read history: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("history rows = %d, want 2 (taken up for review, then decided)", len(rows))
	}
	if rows[1].ToStatus != models.PropertyStatusApproved {
		t.Fatalf("last history row = %q", rows[1].ToStatus)
	}
	if rows[1].Reason == nil || *rows[1].Reason != "Title documents and valuation match the submitted figures" {
		t.Fatalf("the reviewer's reason was not stored: %v", rows[1].Reason)
	}
	if rows[1].ChangedBy == nil || *rows[1].ChangedBy != adminID {
		t.Fatalf("history actor = %v, want the reviewing admin", rows[1].ChangedBy)
	}

	if len(audit.events) != 1 || audit.events[0].Action != "property.review_approve" {
		t.Fatalf("audit events = %+v", audit.events)
	}
	if audit.events[0].Reason != "Title documents and valuation match the submitted figures" {
		t.Fatalf("audit reason = %q", audit.events[0].Reason)
	}

	// The owner hears about the decision, with the reason attached.
	if len(notifier.calls) != 1 {
		t.Fatalf("notifications = %d, want 1 for the owning developer", len(notifier.calls))
	}
	call := notifier.calls[0]
	if call.nType != models.NotificationPropertyApproved {
		t.Fatalf("notification type = %q", call.nType)
	}
	if call.userID != developer.UserID {
		t.Fatalf("notification went to %s, want the developer's account %s", call.userID, developer.UserID)
	}
	if call.body != "Title documents and valuation match the submitted figures" {
		t.Fatalf("notification body should carry the reason, got %q", call.body)
	}
	if call.metadata["property_id"] != property.ID.String() {
		t.Fatalf("notification metadata = %v", call.metadata)
	}
}

// A platform-owned listing has no developer to tell, and saying so must not be
// an error (the decision already committed).
func TestReviewServiceDoesNotNotifyForPlatformOwnedListing(t *testing.T) {
	service, _, propertyRepo, _, notifier, _ := newReviewHarness(t)
	ctx := context.Background()

	property := reviewableProperty(propertyRepo, nil, models.PropertyStatusSubmitted)
	if _, err := service.ReviewListing(ctx, uuid.New(), property.ID, dto.ReviewDecisionRequest{
		Decision: "approve",
		Reason:   "Platform-owned listing, reviewed in house",
	}); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if len(notifier.calls) != 0 {
		t.Fatalf("platform-owned listing notified %d developers, want 0", len(notifier.calls))
	}
}

func TestReviewServiceRequestChangesAndReject(t *testing.T) {
	for _, tc := range []struct {
		decision string
		want     string
	}{
		{"request_changes", models.PropertyStatusChangesRequested},
		{"reject", models.PropertyStatusRejected},
	} {
		t.Run(tc.decision, func(t *testing.T) {
			service, developerRepo, propertyRepo, _, _, _ := newReviewHarness(t)
			ctx := context.Background()

			developer := verifiedDeveloper(developerRepo, models.DeveloperVerificationVerified)
			property := reviewableProperty(propertyRepo, &developer.ID, models.PropertyStatusSubmitted)

			if _, err := service.ReviewListing(ctx, uuid.New(), property.ID, dto.ReviewDecisionRequest{
				Decision: tc.decision,
				Reason:   "The survey plan does not cover the advertised plot",
			}); err != nil {
				t.Fatalf("%s: %v", tc.decision, err)
			}
			if got := propertyRepo.byID[property.ID].Status; got != tc.want {
				t.Fatalf("status = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestReviewServiceRefusesDecisionOutsideReviewLane(t *testing.T) {
	service, developerRepo, propertyRepo, audit, _, _ := newReviewHarness(t)
	ctx := context.Background()

	developer := verifiedDeveloper(developerRepo, models.DeveloperVerificationVerified)
	live := reviewableProperty(propertyRepo, &developer.ID, models.PropertyStatusActive)

	_, err := service.ReviewListing(ctx, uuid.New(), live.ID, dto.ReviewDecisionRequest{
		Decision: "approve",
		Reason:   "Already published, nothing to review",
	})
	var appErr *apperrors.AppError
	if !errors.As(err, &appErr) || appErr.Code != "conflict" {
		t.Fatalf("deciding on a live listing should be a conflict, got %v", err)
	}
	if len(propertyRepo.statusWrites) != 0 {
		t.Fatalf("a refused decision still moved the listing: %v", propertyRepo.statusWrites)
	}
	if len(audit.events) != 0 {
		t.Fatalf("a refused decision was audited as if it happened: %+v", audit.events)
	}

	// A decision word the API never sends (defence for non-HTTP callers).
	if _, err := service.ReviewListing(ctx, uuid.New(), live.ID, dto.ReviewDecisionRequest{
		Decision: "delete", Reason: "nope",
	}); !errors.Is(err, apperrors.ErrValidationFailed) {
		t.Fatalf("unknown decision should be a validation error, got %v", err)
	}
}

func TestReviewServiceVerification(t *testing.T) {
	service, developerRepo, _, audit, notifier, _ := newReviewHarness(t)
	ctx := context.Background()
	adminID := uuid.New()

	pending := verifiedDeveloper(developerRepo, models.DeveloperVerificationPending)

	result, err := service.SetDeveloperVerification(ctx, adminID, pending.ID, dto.DeveloperVerificationRequest{
		Decision: models.DeveloperVerificationVerified,
		Notes:    "CAC certificate and utility bill checked",
	})
	if err != nil {
		t.Fatalf("verify: %v", err)
	}
	if result.VerificationStatus != models.DeveloperVerificationVerified {
		t.Fatalf("status = %q", result.VerificationStatus)
	}
	if !result.CanSubmitListings {
		t.Fatal("a verified organisation must be able to submit listings")
	}
	if result.VerifiedAt == nil || result.VerifiedBy == nil || *result.VerifiedBy != adminID {
		t.Fatalf("verification must record who decided and when, got %+v", result)
	}
	if result.Notes == nil || *result.Notes != "CAC certificate and utility bill checked" {
		t.Fatalf("notes = %v", result.Notes)
	}
	if len(audit.events) != 1 || audit.events[0].Action != "developer.verification_changed" {
		t.Fatalf("audit events = %+v", audit.events)
	}

	// The partner is told, and the reviewer's note is the explanation.
	if len(notifier.calls) != 1 {
		t.Fatalf("notifications = %d, want 1", len(notifier.calls))
	}
	verified := notifier.calls[0]
	if verified.nType != models.NotificationDeveloperVerification {
		t.Fatalf("notification type = %q", verified.nType)
	}
	if verified.userID != pending.UserID {
		t.Fatalf("notification went to %s, want the organisation's account %s", verified.userID, pending.UserID)
	}
	if verified.metadata["decision"] != models.DeveloperVerificationVerified {
		t.Fatalf("notification metadata = %v", verified.metadata)
	}
	if !strings.Contains(verified.body, "CAC certificate and utility bill checked") {
		t.Fatalf("the reviewer's note should reach the partner, got %q", verified.body)
	}

	// Suspension withdraws the ability without erasing the fact it was verified.
	suspended, err := service.SetDeveloperVerification(ctx, adminID, pending.ID, dto.DeveloperVerificationRequest{
		Decision: models.DeveloperVerificationSuspended,
		Notes:    "Two investor complaints under investigation",
	})
	if err != nil {
		t.Fatalf("suspend: %v", err)
	}
	if suspended.CanSubmitListings {
		t.Fatal("a suspended organisation must not be able to submit")
	}
	if suspended.VerifiedAt == nil {
		t.Fatal("suspension should not erase the verification history")
	}
	if len(notifier.calls) != 2 || notifier.calls[1].metadata["decision"] != models.DeveloperVerificationSuspended {
		t.Fatalf("suspension should notify the partner, got %+v", notifier.calls)
	}

	if _, err := service.SetDeveloperVerification(ctx, adminID, pending.ID, dto.DeveloperVerificationRequest{
		Decision: "approved", // not one of the four states
	}); !errors.Is(err, apperrors.ErrValidationFailed) {
		t.Fatalf("unknown verification state should be a validation error, got %v", err)
	}
}

func TestReviewServiceAssignOwner(t *testing.T) {
	service, developerRepo, propertyRepo, audit, _, _ := newReviewHarness(t)
	ctx := context.Background()

	developer := verifiedDeveloper(developerRepo, models.DeveloperVerificationVerified)
	unverified := verifiedDeveloper(developerRepo, models.DeveloperVerificationSuspended)
	property := reviewableProperty(propertyRepo, nil, models.PropertyStatusDraft)

	if _, err := service.AssignOwner(ctx, uuid.New(), property.ID, &developer.ID); err != nil {
		t.Fatalf("assign: %v", err)
	}
	if got := propertyRepo.byID[property.ID].DeveloperID; got == nil || *got != developer.ID {
		t.Fatalf("owner = %v, want %s", got, developer.ID)
	}
	if len(audit.events) != 1 || audit.events[0].Action != "property.owner_assigned" {
		t.Fatalf("audit events = %+v", audit.events)
	}

	// A suspended organisation may not be handed a listing.
	if _, err := service.AssignOwner(ctx, uuid.New(), property.ID, &unverified.ID); !errors.Is(err, apperrors.ErrValidationFailed) {
		t.Fatalf("assigning a suspended developer should be refused, got %v", err)
	}

	// Null hands it back to the platform.
	if _, err := service.AssignOwner(ctx, uuid.New(), property.ID, nil); err != nil {
		t.Fatalf("clear owner: %v", err)
	}
	if propertyRepo.byID[property.ID].DeveloperID != nil {
		t.Fatal("owner should be nil after clearing")
	}

	// Assigning the same owner twice is a no-op, not a second audit row.
	before := len(audit.events)
	if _, err := service.AssignOwner(ctx, uuid.New(), property.ID, nil); err != nil {
		t.Fatalf("repeat clear: %v", err)
	}
	if len(audit.events) != before {
		t.Fatal("a no-op owner change wrote an audit row")
	}

	// A developer that does not exist is a 404, not a 500.
	if _, err := service.AssignOwner(ctx, uuid.New(), property.ID, ptrUUID(uuid.New())); err == nil {
		t.Fatal("assigning a missing developer should fail")
	}
}

func ptrUUID(id uuid.UUID) *uuid.UUID { return &id }
