package services

import (
	"context"
	"errors"
	"mime/multipart"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"github.com/mannykings2/propvest-backend/internal/dto"
	apperrors "github.com/mannykings2/propvest-backend/internal/errors"
	"github.com/mannykings2/propvest-backend/internal/models"
	"github.com/mannykings2/propvest-backend/internal/repositories"
)

// The developer portal's whole security story is "the owner comes from the
// token, never from the request". These tests pin the two halves of that:
//
//	the repository is always asked about *this account's* organisation,
//	and another developer's listing reads as not found rather than forbidden
//	(403 would confirm that the listing exists).
//
// The property repository is a fake here, deliberately: what is under test is
// which developer id the service hands it, and a fake records that exactly.
// The audit write is not faked — SubmitForReview inserts its history row in a
// real transaction, so the row is checked in a real (in-memory) database.

// ─── fakes ─────────────────────────────────────────────────────────────────

type fakeDeveloperRepo struct {
	repositories.DeveloperRepository // unreachable methods stay nil
	byUser                           map[uuid.UUID]*models.Developer
}

func (f *fakeDeveloperRepo) FindByUserID(_ context.Context, userID uuid.UUID) (*models.Developer, error) {
	developer, ok := f.byUser[userID]
	if !ok {
		return nil, gorm.ErrRecordNotFound
	}
	return developer, nil
}

type fakePropertyRepo struct {
	repositories.PropertyRepository
	properties    map[uuid.UUID]*models.Property
	lastFilter    repositories.PropertyFilter
	statusUpdates []string
}

func (f *fakePropertyRepo) List(_ context.Context, filter repositories.PropertyFilter) ([]*models.Property, int64, error) {
	f.lastFilter = filter
	var out []*models.Property
	for _, property := range f.properties {
		if filter.DeveloperID != nil {
			if property.DeveloperID == nil || *property.DeveloperID != *filter.DeveloperID {
				continue
			}
		}
		out = append(out, property)
	}
	return out, int64(len(out)), nil
}

func (f *fakePropertyRepo) FindOwnedByID(_ context.Context, id uuid.UUID, developerID uuid.UUID) (*models.Property, error) {
	property, ok := f.properties[id]
	if !ok || property.DeveloperID == nil || *property.DeveloperID != developerID {
		return nil, gorm.ErrRecordNotFound
	}
	return property, nil
}

func (f *fakePropertyRepo) UpdateStatus(_ context.Context, id uuid.UUID, expectedFrom, newTo string, _ *gorm.DB) error {
	property, ok := f.properties[id]
	if !ok || property.Status != expectedFrom {
		return gorm.ErrRecordNotFound
	}
	property.Status = newTo
	f.statusUpdates = append(f.statusUpdates, expectedFrom+"→"+newTo)
	return nil
}

type fakePropertyService struct {
	PropertyService // unreachable methods stay nil
	ownerSeen       *uuid.UUID
	createCalls     int
	updateCalls     int
	updateSeen      dto.UpdatePropertyRequest
	documentCalls   int
	documentSeen    dto.UploadDocumentRequest
	documentTypes   []string
}

func (f *fakePropertyService) DocumentTypes(_ context.Context, _ uuid.UUID) ([]string, error) {
	return f.documentTypes, nil
}

func (f *fakePropertyService) GetAdminProperty(_ context.Context, _ uuid.UUID) (*dto.PropertyAdminResponse, error) {
	return &dto.PropertyAdminResponse{}, nil
}

func (f *fakePropertyService) CreatePropertyForOwner(_ context.Context, createdBy uuid.UUID, developerID *uuid.UUID, _ dto.CreatePropertyRequest) (*dto.PropertyCreatedResponse, error) {
	f.createCalls++
	f.ownerSeen = developerID
	return &dto.PropertyCreatedResponse{ID: uuid.New(), Status: models.PropertyStatusDraft}, nil
}

func (f *fakePropertyService) UpdateProperty(_ context.Context, _ uuid.UUID, _ uuid.UUID, req dto.UpdatePropertyRequest) (*dto.PropertyAdminResponse, error) {
	f.updateCalls++
	f.updateSeen = req
	return &dto.PropertyAdminResponse{}, nil
}

func (f *fakePropertyService) UploadDocument(_ context.Context, _ uuid.UUID, _ uuid.UUID, _ *multipart.FileHeader, req dto.UploadDocumentRequest) (*dto.DocumentUploadedResponse, error) {
	f.documentCalls++
	f.documentSeen = req
	return &dto.DocumentUploadedResponse{DocumentID: uuid.New()}, nil
}

// fakeAdminUsers stands in for the account lookup the submit path uses to find
// the people who can review a listing.
type fakeAdminUsers struct {
	repositories.UserRepository
	ids []uuid.UUID
}

func (f *fakeAdminUsers) ListIDsByRoles(_ context.Context, _ []string) ([]uuid.UUID, error) {
	return f.ids, nil
}

// ─── harness ───────────────────────────────────────────────────────────────

func newDeveloperHarness(t *testing.T) (DeveloperService, *fakeDeveloperRepo, *fakePropertyRepo, *fakePropertyService, *recordingNotifier, *gorm.DB) {
	t.Helper()

	dsn := "file:" + uuid.NewString() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: gormlogger.Default.LogMode(gormlogger.Silent),
	})
	if err != nil {
		t.Fatalf("open in-memory db: %v", err)
	}
	// Only the audit table is real. Postgres-only model defaults mean the rest of
	// the schema cannot be created by AutoMigrate here (the repository tests that
	// need SQL use hand-written DDL, see offplan_pricing_test.go).
	if err := db.Exec(`CREATE TABLE property_status_history (
		id TEXT, property_id TEXT, from_status TEXT, to_status TEXT,
		changed_by TEXT, reason TEXT, created_at DATETIME)`).Error; err != nil {
		t.Fatalf("create history table: %v", err)
	}

	developerRepo := &fakeDeveloperRepo{byUser: map[uuid.UUID]*models.Developer{}}
	propertyRepo := &fakePropertyRepo{properties: map[uuid.UUID]*models.Property{}}
	// A listing in this harness has the wizard's three documents unless a test
	// says otherwise, so the submit tests exercise the move they are about.
	propertyService := &fakePropertyService{documentTypes: []string{"title_document", "survey_plan", "building_approval"}}

	notifier := &recordingNotifier{}
	admins := &fakeAdminUsers{ids: []uuid.UUID{uuid.New(), uuid.New()}}

	service := NewDeveloperService(developerRepo, propertyRepo, propertyService, admins, notifier, db)
	return service, developerRepo, propertyRepo, propertyService, notifier, db
}

func seedDeveloper(repo *fakeDeveloperRepo, status string) (*models.Developer, uuid.UUID) {
	userID := uuid.New()
	developer := &models.Developer{
		ID:                 uuid.New(),
		UserID:             userID,
		OrganizationName:   "Harness Estates",
		ContactEmail:       "harness@example.test",
		Country:            "Nigeria",
		VerificationStatus: status,
	}
	repo.byUser[userID] = developer
	return developer, userID
}

// withNumbers gives a seeded listing the financials the create path would have
// enforced, so an edit can be judged against them.
func withNumbers(property *models.Property) *models.Property {
	property.TargetAmount = 100_000_00
	property.UnitPrice = 1_000_00
	property.TotalUnits = 100
	property.MinimumInvestment = 10_000_00
	launch := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	maturity := time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC)
	property.LaunchDate = &launch
	property.ExpectedCompletionDate = &maturity
	return property
}

func seedProperty(repo *fakePropertyRepo, developerID *uuid.UUID, status string) *models.Property {
	property := &models.Property{
		ID:          uuid.New(),
		Title:       "Harness Court",
		Slug:        "harness-court-" + uuid.NewString()[:8],
		Status:      status,
		DeveloperID: developerID,
	}
	repo.properties[property.ID] = property
	return property
}

// ─── tests ─────────────────────────────────────────────────────────────────

func TestDeveloperServiceScopesToOwner(t *testing.T) {
	service, developerRepo, propertyRepo, _, _, _ := newDeveloperHarness(t)
	ctx := context.Background()

	developerA, userA := seedDeveloper(developerRepo, models.DeveloperVerificationVerified)
	developerB, _ := seedDeveloper(developerRepo, models.DeveloperVerificationVerified)

	listingA := seedProperty(propertyRepo, &developerA.ID, models.PropertyStatusDraft)
	listingB := seedProperty(propertyRepo, &developerB.ID, models.PropertyStatusInReview)

	page, err := service.ListProperties(ctx, userA, dto.PropertyFilterRequest{Page: 1, PageSize: 20})
	if err != nil {
		t.Fatalf("list own properties: %v", err)
	}
	if propertyRepo.lastFilter.DeveloperID == nil || *propertyRepo.lastFilter.DeveloperID != developerA.ID {
		t.Fatalf("list was not scoped to the account's organisation, got %v", propertyRepo.lastFilter.DeveloperID)
	}
	if len(page.Properties) != 1 {
		t.Fatalf("developer A should see only their own listing, got %d", len(page.Properties))
	}

	if _, err := service.GetProperty(ctx, userA, listingB.ID); !errors.Is(err, apperrors.ErrPropertyNotFound) {
		t.Fatalf("another developer's listing must read as not found, got %v", err)
	}
	if _, err := service.SubmitForReview(ctx, userA, listingB.ID, dto.SubmitForReviewRequest{}); !errors.Is(err, apperrors.ErrPropertyNotFound) {
		t.Fatalf("another developer's listing must not be submittable, got %v", err)
	}
	if _, err := service.UpdateProperty(ctx, userA, listingB.ID, dto.DeveloperUpdatePropertyRequest{}); !errors.Is(err, apperrors.ErrPropertyNotFound) {
		t.Fatalf("another developer's listing must not be editable, got %v", err)
	}
	if _, err := service.WithdrawProperty(ctx, userA, listingB.ID); !errors.Is(err, apperrors.ErrPropertyNotFound) {
		t.Fatalf("another developer's listing must not be withdrawable, got %v", err)
	}
	if _, err := service.UploadDocument(ctx, userA, listingB.ID, &multipart.FileHeader{Filename: "x.pdf"},
		dto.DeveloperUploadDocumentRequest{DocumentType: "title_document", Title: "Not mine"}); !errors.Is(err, apperrors.ErrPropertyNotFound) {
		t.Fatalf("evidence must not be attachable to another developer's listing, got %v", err)
	}

	if propertyRepo.properties[listingB.ID].Status != models.PropertyStatusInReview {
		t.Fatal("the attempted submit changed another developer's listing")
	}
	if len(propertyRepo.statusUpdates) != 0 {
		t.Fatalf("no status update should have happened, got %v", propertyRepo.statusUpdates)
	}

	// A's own draft is still reachable.
	if _, err := service.GetProperty(ctx, userA, listingA.ID); err != nil {
		t.Fatalf("owner should read their own listing: %v", err)
	}
}

func TestDeveloperServiceSubmitForReview(t *testing.T) {
	service, developerRepo, propertyRepo, _, notifier, db := newDeveloperHarness(t)
	ctx := context.Background()

	developer, userID := seedDeveloper(developerRepo, models.DeveloperVerificationVerified)
	draft := seedProperty(propertyRepo, &developer.ID, models.PropertyStatusDraft)

	if _, err := service.SubmitForReview(ctx, userID, draft.ID, dto.SubmitForReviewRequest{
		Note: "Added the valuation report",
	}); err != nil {
		t.Fatalf("submit own draft: %v", err)
	}

	if got := propertyRepo.properties[draft.ID].Status; got != models.PropertyStatusSubmitted {
		t.Fatalf("status after submit = %q, want %q", got, models.PropertyStatusSubmitted)
	}
	if len(propertyRepo.statusUpdates) != 1 || propertyRepo.statusUpdates[0] != "draft→submitted" {
		t.Fatalf("expected one draft→submitted move, got %v", propertyRepo.statusUpdates)
	}

	// The queue has to hear about it, or submissions pile up unseen.
	if len(notifier.calls) != 2 {
		t.Fatalf("submitting should notify every admin, got %d notifications", len(notifier.calls))
	}
	for _, call := range notifier.calls {
		if call.nType != models.NotificationPropertySubmitted {
			t.Fatalf("admin notification type = %q, want %q", call.nType, models.NotificationPropertySubmitted)
		}
		if !strings.Contains(call.body, "Added the valuation report") {
			t.Fatalf("admin notification dropped the developer's note: %q", call.body)
		}
		if call.metadata["property_id"] != draft.ID.String() {
			t.Fatalf("admin notification metadata property_id = %v, want %s", call.metadata["property_id"], draft.ID)
		}
	}

	var history models.PropertyStatusHistory
	if err := db.Where("property_id = ?", draft.ID).First(&history).Error; err != nil {
		t.Fatalf("status history missing: %v", err)
	}
	if history.FromStatus == nil || *history.FromStatus != models.PropertyStatusDraft {
		t.Fatalf("history from_status = %v, want draft", history.FromStatus)
	}
	if history.ToStatus != models.PropertyStatusSubmitted {
		t.Fatalf("history to_status = %q", history.ToStatus)
	}
	if history.ChangedBy == nil || *history.ChangedBy != userID {
		t.Fatalf("history changed_by = %v, want the submitting user", history.ChangedBy)
	}
	if history.Reason == nil || *history.Reason != "Added the valuation report" {
		t.Fatalf("the developer's note should become the history reason, got %v", history.Reason)
	}

	// Submitted only goes to review: a second submit has nothing legal to do.
	_, err := service.SubmitForReview(ctx, userID, draft.ID, dto.SubmitForReviewRequest{})
	if err == nil {
		t.Fatal("submitting a listing that is already submitted should be refused")
	}
	var appErr *apperrors.AppError
	if !errors.As(err, &appErr) || appErr.Code != "conflict" {
		t.Fatalf("a refused move should be a 409-worthy conflict, got %v", err)
	}
	if len(propertyRepo.statusUpdates) != 1 {
		t.Fatalf("the refused submit still moved the listing: %v", propertyRepo.statusUpdates)
	}
}

// A submission missing the wizard's evidence is refused before it reaches the
// queue, and the refusal says which documents are absent.
func TestDeveloperServiceSubmitRequiresWizardDocuments(t *testing.T) {
	service, developerRepo, propertyRepo, propertyService, notifier, _ := newDeveloperHarness(t)
	ctx := context.Background()

	developer, userID := seedDeveloper(developerRepo, models.DeveloperVerificationVerified)
	draft := seedProperty(propertyRepo, &developer.ID, models.PropertyStatusDraft)
	// The title is attached, but a certificate is not one of the required three.
	propertyService.documentTypes = []string{"title_document", "certificate"}

	_, err := service.SubmitForReview(ctx, userID, draft.ID, dto.SubmitForReviewRequest{})
	if !errors.Is(err, apperrors.ErrValidationFailed) {
		t.Fatalf("an incomplete submission should be a validation error, got %v", err)
	}
	message := err.Error()
	if !strings.Contains(message, "survey plan") || !strings.Contains(message, "building approval") {
		t.Fatalf("the refusal should name the missing documents, got %q", message)
	}
	if strings.Contains(message, "title document") {
		t.Fatalf("the refusal named a document that is attached: %q", message)
	}
	if got := propertyRepo.properties[draft.ID].Status; got != models.PropertyStatusDraft {
		t.Fatalf("a refused submission moved the listing to %q", got)
	}
	if len(notifier.calls) != 0 {
		t.Fatalf("a refused submission notified %d admins", len(notifier.calls))
	}
}

// A submission with no note must not leak the internal status-history reason
// ("Developer submitted listing for review") into an admin's inbox.
func TestDeveloperServiceSubmitWithoutNoteHasNoPlaceholder(t *testing.T) {
	service, developerRepo, propertyRepo, _, notifier, _ := newDeveloperHarness(t)
	ctx := context.Background()

	developer, userID := seedDeveloper(developerRepo, models.DeveloperVerificationVerified)
	draft := seedProperty(propertyRepo, &developer.ID, models.PropertyStatusDraft)

	if _, err := service.SubmitForReview(ctx, userID, draft.ID, dto.SubmitForReviewRequest{}); err != nil {
		t.Fatalf("submit own draft: %v", err)
	}
	if len(notifier.calls) != 2 {
		t.Fatalf("admins notified = %d, want one per admin", len(notifier.calls))
	}
	if body := notifier.calls[0].body; body != "Harness Estates submitted a listing for review." {
		t.Fatalf("admin notification body = %q", body)
	}
}

// A listing a reviewer sent back has to be editable, or "request changes" is a
// dead end: the partner can read the reason but do nothing with it.
func TestDeveloperServiceEditsListingReturnedForChanges(t *testing.T) {
	service, developerRepo, propertyRepo, propertyService, _, _ := newDeveloperHarness(t)
	ctx := context.Background()

	developer, userID := seedDeveloper(developerRepo, models.DeveloperVerificationVerified)
	listing := withNumbers(seedProperty(propertyRepo, &developer.ID, models.PropertyStatusChangesRequested))

	title := "Harness Court — Revised"
	if _, err := service.UpdateProperty(ctx, userID, listing.ID, dto.DeveloperUpdatePropertyRequest{Title: &title}); err != nil {
		t.Fatalf("edit own returned listing: %v", err)
	}

	if propertyService.updateCalls != 1 {
		t.Fatalf("the property service was asked to save %d times, want 1", propertyService.updateCalls)
	}
	if propertyService.updateSeen.Title == nil || *propertyService.updateSeen.Title != title {
		t.Fatalf("the edit did not reach the update: %v", propertyService.updateSeen.Title)
	}
	// featured/verified/trending are the platform's calls; the portal's body has
	// no fields for them, so the request handed on must leave them unset.
	if seen := propertyService.updateSeen; seen.Featured != nil || seen.Verified != nil || seen.Trending != nil {
		t.Fatal("a developer edit tried to set a platform flag")
	}
	if got := propertyRepo.properties[listing.ID].Status; got != models.PropertyStatusChangesRequested {
		t.Fatalf("editing changed the status to %q, want it left at changes_requested", got)
	}
	if len(propertyRepo.statusUpdates) != 0 {
		t.Fatalf("editing must not move the listing, got %v", propertyRepo.statusUpdates)
	}
}

// The reviewer decides on the version that was sent, so a listing under review
// is frozen.
func TestDeveloperServiceCannotEditSubmittedListing(t *testing.T) {
	service, developerRepo, propertyRepo, propertyService, _, _ := newDeveloperHarness(t)
	ctx := context.Background()

	developer, userID := seedDeveloper(developerRepo, models.DeveloperVerificationVerified)
	listing := withNumbers(seedProperty(propertyRepo, &developer.ID, models.PropertyStatusSubmitted))

	title := "Edited While Under Review"
	_, err := service.UpdateProperty(ctx, userID, listing.ID, dto.DeveloperUpdatePropertyRequest{Title: &title})
	var appErr *apperrors.AppError
	if !errors.As(err, &appErr) || appErr.Code != "conflict" {
		t.Fatalf("editing a submitted listing should be a 409-worthy conflict, got %v", err)
	}
	if propertyService.updateCalls != 0 {
		t.Fatal("a frozen listing reached the property service")
	}
}

// The create path enforces target = unit_price × total_units; an edit must not
// be able to save a listing the reviewer would reject on sight.
func TestDeveloperServiceEditRejectsImpossibleNumbers(t *testing.T) {
	service, developerRepo, propertyRepo, propertyService, _, _ := newDeveloperHarness(t)
	ctx := context.Background()

	developer, userID := seedDeveloper(developerRepo, models.DeveloperVerificationVerified)
	listing := withNumbers(seedProperty(propertyRepo, &developer.ID, models.PropertyStatusChangesRequested))

	// 999.00 × 100 units no longer matches the 100,000.00 target.
	wrongUnitPrice := int64(999_00)
	_, err := service.UpdateProperty(ctx, userID, listing.ID, dto.DeveloperUpdatePropertyRequest{UnitPrice: &wrongUnitPrice})
	if !errors.Is(err, apperrors.ErrValidationFailed) {
		t.Fatalf("an impossible unit_price should be refused as a validation error, got %v", err)
	}
	if propertyService.updateCalls != 0 {
		t.Fatal("an invalid edit reached the property service")
	}
}

func TestDeveloperServiceWithdrawReturnsListingToDraft(t *testing.T) {
	service, developerRepo, propertyRepo, _, _, db := newDeveloperHarness(t)
	ctx := context.Background()

	developer, userID := seedDeveloper(developerRepo, models.DeveloperVerificationVerified)
	listing := seedProperty(propertyRepo, &developer.ID, models.PropertyStatusSubmitted)

	if _, err := service.WithdrawProperty(ctx, userID, listing.ID); err != nil {
		t.Fatalf("withdraw own submitted listing: %v", err)
	}

	if got := propertyRepo.properties[listing.ID].Status; got != models.PropertyStatusDraft {
		t.Fatalf("status after withdraw = %q, want draft", got)
	}
	if len(propertyRepo.statusUpdates) != 1 || propertyRepo.statusUpdates[0] != "submitted→draft" {
		t.Fatalf("expected one submitted→draft move, got %v", propertyRepo.statusUpdates)
	}

	var history models.PropertyStatusHistory
	if err := db.Where("property_id = ?", listing.ID).First(&history).Error; err != nil {
		t.Fatalf("status history missing: %v", err)
	}
	if history.FromStatus == nil || *history.FromStatus != models.PropertyStatusSubmitted {
		t.Fatalf("history from_status = %v, want submitted", history.FromStatus)
	}
	if history.ToStatus != models.PropertyStatusDraft {
		t.Fatalf("history to_status = %q, want draft", history.ToStatus)
	}
	if history.ChangedBy == nil || *history.ChangedBy != userID {
		t.Fatalf("history changed_by = %v, want the withdrawing user", history.ChangedBy)
	}
	if history.Reason == nil || !strings.Contains(*history.Reason, "withdrew") {
		t.Fatalf("history should record the withdrawal, got %v", history.Reason)
	}

	// A draft is not in the queue, so a second withdraw has nothing to do.
	_, err := service.WithdrawProperty(ctx, userID, listing.ID)
	var appErr *apperrors.AppError
	if !errors.As(err, &appErr) || appErr.Code != "conflict" {
		t.Fatalf("withdrawing a draft should be a 409-worthy conflict, got %v", err)
	}
	if len(propertyRepo.statusUpdates) != 1 {
		t.Fatalf("the refused withdraw still moved the listing: %v", propertyRepo.statusUpdates)
	}
}

// The wizard's three required documents (title, survey plan, building approval)
// are evidence for the reviewer, so they must land private even though the
// shared admin upload path has a public flag the portal does not expose.
func TestDeveloperServiceUploadsPrivateDocument(t *testing.T) {
	service, developerRepo, propertyRepo, propertyService, _, _ := newDeveloperHarness(t)
	ctx := context.Background()

	developer, userID := seedDeveloper(developerRepo, models.DeveloperVerificationVerified)
	listing := seedProperty(propertyRepo, &developer.ID, models.PropertyStatusChangesRequested)

	result, err := service.UploadDocument(ctx, userID, listing.ID, &multipart.FileHeader{Filename: "title.pdf"},
		dto.DeveloperUploadDocumentRequest{DocumentType: "title_document", Title: "Property title deed"})
	if err != nil {
		t.Fatalf("upload evidence to own returned listing: %v", err)
	}
	if result == nil || result.DocumentID == uuid.Nil {
		t.Fatalf("upload returned no document: %+v", result)
	}
	if propertyService.documentCalls != 1 {
		t.Fatalf("the upload path was called %d times, want 1", propertyService.documentCalls)
	}
	if propertyService.documentSeen.IsPublic {
		t.Fatal("a developer upload asked for a public document")
	}
	if got := propertyService.documentSeen.DocumentType; got != "title_document" {
		t.Fatalf("document_type = %q, want title_document", got)
	}
	if got := propertyRepo.properties[listing.ID].Status; got != models.PropertyStatusChangesRequested {
		t.Fatalf("uploading evidence changed the status to %q", got)
	}
}

// Uploading evidence is preparation, not submission: an organisation still
// waiting for verification can finish its wizard, and is stopped at submit.
func TestDeveloperServicePendingOrganisationCanUploadEvidence(t *testing.T) {
	service, developerRepo, propertyRepo, propertyService, _, _ := newDeveloperHarness(t)
	ctx := context.Background()

	developer, userID := seedDeveloper(developerRepo, models.DeveloperVerificationPending)
	listing := seedProperty(propertyRepo, &developer.ID, models.PropertyStatusDraft)

	if _, err := service.UploadDocument(ctx, userID, listing.ID, &multipart.FileHeader{Filename: "survey.pdf"},
		dto.DeveloperUploadDocumentRequest{DocumentType: "survey_plan", Title: "Survey plan"}); err != nil {
		t.Fatalf("a pending organisation should be able to prepare its draft: %v", err)
	}
	if propertyService.documentCalls != 1 {
		t.Fatalf("the upload path was called %d times, want 1", propertyService.documentCalls)
	}
}

// Evidence is part of the version the reviewer was sent, so a queued listing is
// frozen here for the same reason it is frozen for edits.
func TestDeveloperServiceCannotUploadToFrozenListing(t *testing.T) {
	service, developerRepo, propertyRepo, propertyService, _, _ := newDeveloperHarness(t)
	ctx := context.Background()

	developer, userID := seedDeveloper(developerRepo, models.DeveloperVerificationVerified)
	listing := seedProperty(propertyRepo, &developer.ID, models.PropertyStatusInReview)

	_, err := service.UploadDocument(ctx, userID, listing.ID, &multipart.FileHeader{Filename: "title.pdf"},
		dto.DeveloperUploadDocumentRequest{DocumentType: "title_document", Title: "Property title deed"})
	var appErr *apperrors.AppError
	if !errors.As(err, &appErr) || appErr.Code != "conflict" {
		t.Fatalf("uploading to a listing under review should be a 409-worthy conflict, got %v", err)
	}
	if propertyService.documentCalls != 0 {
		t.Fatal("a frozen listing reached the upload path")
	}
}

func TestDeveloperServiceUnverifiedCannotSubmit(t *testing.T) {
	service, developerRepo, propertyRepo, propertyService, notifier, _ := newDeveloperHarness(t)
	ctx := context.Background()

	developer, userID := seedDeveloper(developerRepo, models.DeveloperVerificationPending)
	draft := seedProperty(propertyRepo, &developer.ID, models.PropertyStatusDraft)

	if _, err := service.SubmitForReview(ctx, userID, draft.ID, dto.SubmitForReviewRequest{}); !errors.Is(err, apperrors.ErrForbidden) {
		t.Fatalf("a pending organisation must not submit, got %v", err)
	}
	if _, err := service.CreateProperty(ctx, userID, sampleCreateRequest()); !errors.Is(err, apperrors.ErrForbidden) {
		t.Fatalf("a pending organisation must not create listings, got %v", err)
	}
	if propertyService.createCalls != 0 {
		t.Fatal("the unverified create reached the property service")
	}
	if len(notifier.calls) != 0 {
		t.Fatalf("a refused submit must not page the admins, got %d notifications", len(notifier.calls))
	}

	profile, err := service.GetProfile(ctx, userID)
	if err != nil {
		t.Fatalf("profile: %v", err)
	}
	if profile.CanSubmitListings {
		t.Fatal("profile reports can_submit_listings for a pending organisation")
	}
	if profile.VerificationStatus != models.DeveloperVerificationPending {
		t.Fatalf("profile status = %q", profile.VerificationStatus)
	}
}

func TestDeveloperServiceCreateUsesOrganisationAsOwner(t *testing.T) {
	service, developerRepo, _, propertyService, _, _ := newDeveloperHarness(t)
	ctx := context.Background()

	developer, userID := seedDeveloper(developerRepo, models.DeveloperVerificationVerified)

	created, err := service.CreateProperty(ctx, userID, sampleCreateRequest())
	if err != nil {
		t.Fatalf("create listing: %v", err)
	}
	if created.Status != models.PropertyStatusDraft {
		t.Fatalf("a new listing must start as draft, got %q", created.Status)
	}
	if propertyService.ownerSeen == nil {
		t.Fatal("creation did not pass an owner to the property service")
	}
	if *propertyService.ownerSeen != developer.ID {
		t.Fatalf("owner = %s, want the organisation %s (not the user id %s)",
			*propertyService.ownerSeen, developer.ID, userID)
	}
}

func TestDeveloperServiceUnknownAccountHasNoOrganisation(t *testing.T) {
	service, _, _, _, _, _ := newDeveloperHarness(t)

	_, err := service.GetProfile(context.Background(), uuid.New())
	if !errors.Is(err, apperrors.ErrForbidden) {
		t.Fatalf("an account without an organisation should be refused, got %v", err)
	}
}

func sampleCreateRequest() dto.CreatePropertyRequest {
	return dto.CreatePropertyRequest{
		Title:              "Harness Gardens Phase Two",
		Description:        "A seeded request used to exercise developer listing creation end to end.",
		PropertyType:       "residential",
		Address:            "12 Harness Gardens",
		City:               "Lagos",
		State:              "Lagos",
		Country:            "Nigeria",
		TargetAmount:       100_000_00,
		MinimumInvestment:  10_000_00,
		UnitPrice:          1_000_00,
		TotalUnits:         100,
		ROIPercent:         12,
		InvestmentDuration: 12,
		LaunchDate:         "2027-01-01",
		MaturityDate:       "2028-01-01",
	}
}
