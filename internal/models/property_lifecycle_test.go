package models

import (
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestValidatePropertyTransition(t *testing.T) {
	cases := []struct {
		name    string
		from    string
		to      string
		wantErr bool
	}{
		// Review lane — allowed
		{"draft to submitted", PropertyStatusDraft, PropertyStatusSubmitted, false},
		{"draft to active (existing admin publish)", PropertyStatusDraft, PropertyStatusActive, false},
		{"submitted to in_review", PropertyStatusSubmitted, PropertyStatusInReview, false},
		{"submitted withdrawn to draft", PropertyStatusSubmitted, PropertyStatusDraft, false},
		{"in_review to approved", PropertyStatusInReview, PropertyStatusApproved, false},
		{"in_review to changes_requested", PropertyStatusInReview, PropertyStatusChangesRequested, false},
		{"in_review to rejected", PropertyStatusInReview, PropertyStatusRejected, false},
		{"changes_requested resubmitted", PropertyStatusChangesRequested, PropertyStatusSubmitted, false},
		{"approved published", PropertyStatusApproved, PropertyStatusActive, false},
		{"rejected reworked", PropertyStatusRejected, PropertyStatusDraft, false},

		// Market lane — allowed
		{"active to funded", PropertyStatusActive, PropertyStatusFunded, false},
		{"active to completed", PropertyStatusActive, PropertyStatusCompleted, false},
		{"funded to completed", PropertyStatusFunded, PropertyStatusCompleted, false},

		// Review cannot be skipped
		{"draft straight to approved", PropertyStatusDraft, PropertyStatusApproved, true},
		{"draft straight to in_review", PropertyStatusDraft, PropertyStatusInReview, true},
		{"submitted straight to approved", PropertyStatusSubmitted, PropertyStatusApproved, true},
		{"submitted straight to active", PropertyStatusSubmitted, PropertyStatusActive, true},
		{"changes_requested straight to approved", PropertyStatusChangesRequested, PropertyStatusApproved, true},

		// Market lane cannot go backwards or jump
		{"active back to draft", PropertyStatusActive, PropertyStatusDraft, true},
		{"active to rejected", PropertyStatusActive, PropertyStatusRejected, true},
		{"funded to active", PropertyStatusFunded, PropertyStatusActive, true},
		{"completed to anything", PropertyStatusCompleted, PropertyStatusActive, true},
		{"approved to rejected", PropertyStatusApproved, PropertyStatusRejected, true},

		// Nonsense
		{"no self-transition", PropertyStatusActive, PropertyStatusActive, true},
		{"unknown current status", "published", PropertyStatusActive, true},
		{"unknown target status", PropertyStatusDraft, "", true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidatePropertyTransition(tc.from, tc.to)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("%s → %s should be refused", tc.from, tc.to)
				}
				if !errors.Is(err, ErrPropertyTransition) {
					t.Fatalf("error should wrap ErrPropertyTransition, got %v", err)
				}
				// Known-status refusals name both sides; an unknown-status error names
				// the offending value instead, so only assert what it can carry.
				if IsValidPropertyStatus(tc.from) && IsValidPropertyStatus(tc.to) {
					if !strings.Contains(err.Error(), tc.from) || !strings.Contains(err.Error(), tc.to) {
						t.Fatalf("error should name both statuses, got %q", err.Error())
					}
				} else if !strings.Contains(err.Error(), "unknown") {
					t.Fatalf("unknown-status error should say which value is unknown, got %q", err.Error())
				}
				return
			}
			if err != nil {
				t.Fatalf("%s → %s should be allowed, got %v", tc.from, tc.to, err)
			}
		})
	}
}

// The Go table and the database CHECK constraint must agree, or a status the
// service accepts is refused by Postgres (a 500) and a status the service
// cannot reach is dead weight in the schema.
func TestLifecycleMigrationMatchesModel(t *testing.T) {
	raw, err := os.ReadFile("../database/migrations/000039_developer_ownership.up.sql")
	if err != nil {
		t.Fatalf("cannot read migration 000039: %v", err)
	}
	sql := string(raw)

	for _, status := range PropertyStatuses() {
		if !strings.Contains(sql, "'"+status+"'") {
			t.Errorf("migration 000039 does not mention status %q", status)
		}
	}
	if !strings.Contains(sql, "verification_status IN ('pending', 'verified', 'suspended', 'rejected')") {
		t.Error("migration 000039 is missing the developer verification constraint")
	}
	if !strings.Contains(sql, "developer_id") {
		t.Error("migration 000039 does not add properties.developer_id")
	}
}

func TestPropertyStatusLists(t *testing.T) {
	if got := len(PropertyStatuses()); got != 9 {
		t.Fatalf("expected 9 statuses, got %d", got)
	}
	for _, status := range PropertyStatuses() {
		if !IsValidPropertyStatus(status) {
			t.Errorf("%q is listed but not a valid status", status)
		}
	}
	if IsValidPropertyStatus("published") {
		t.Error("unknown status should not be valid")
	}

	public := PublicPropertyStatuses()
	for _, status := range public {
		if IsReviewPropertyStatus(status) {
			t.Errorf("%q is public but belongs to the review lane", status)
		}
	}
	if len(public) != 3 {
		t.Errorf("expected 3 public statuses, got %d", len(public))
	}
}

// A listing under review must never be readable as an opportunity.
func TestPropertyIsPublicExcludesReviewLane(t *testing.T) {
	for _, status := range []string{
		PropertyStatusDraft,
		PropertyStatusSubmitted,
		PropertyStatusInReview,
		PropertyStatusChangesRequested,
		PropertyStatusApproved,
		PropertyStatusRejected,
	} {
		p := &Property{Status: status}
		if p.IsPublic() {
			t.Errorf("property in %q must not be public", status)
		}
	}
	for _, status := range PublicPropertyStatuses() {
		p := &Property{Status: status}
		if !p.IsPublic() {
			t.Errorf("property in %q should be public", status)
		}
	}
}

func TestPropertyReviewHelpers(t *testing.T) {
	submittable := []string{PropertyStatusDraft, PropertyStatusChangesRequested}
	for _, status := range PropertyStatuses() {
		p := &Property{Status: status}
		want := false
		for _, candidate := range submittable {
			if candidate == status {
				want = true
			}
		}
		if got := p.CanSubmitForReview(); got != want {
			t.Errorf("%q CanSubmitForReview = %v, want %v", status, got, want)
		}
	}

	if !(&Property{Status: PropertyStatusApproved}).IsApproved() {
		t.Error("approved property should report IsApproved")
	}
	if (&Property{Status: PropertyStatusActive}).IsApproved() {
		t.Error("active property is published, not merely approved")
	}
	if !(&Property{Status: PropertyStatusSubmitted}).IsReviewLane() {
		t.Error("submitted belongs to the review lane")
	}
	if (&Property{Status: PropertyStatusActive}).IsReviewLane() {
		t.Error("active does not belong to the review lane")
	}
}

func TestDeveloperCanSubmitListings(t *testing.T) {
	cases := map[string]bool{
		DeveloperVerificationPending:   false,
		DeveloperVerificationVerified:  true,
		DeveloperVerificationSuspended: false,
		DeveloperVerificationRejected:  false,
		"":                             false,
		"active":                       false,
	}
	for status, want := range cases {
		d := &Developer{VerificationStatus: status}
		if got := d.CanSubmitListings(); got != want {
			t.Errorf("%q CanSubmitListings = %v, want %v", status, got, want)
		}
	}

	// Validity is a separate question from permission: a pending or suspended
	// organisation is a real state, it simply may not submit.
	validity := map[string]bool{
		DeveloperVerificationPending:   true,
		DeveloperVerificationVerified:  true,
		DeveloperVerificationSuspended: true,
		DeveloperVerificationRejected:  true,
		"":                             false,
		"active":                       false,
	}
	for status, want := range validity {
		if got := IsValidDeveloperVerificationStatus(status); got != want {
			t.Errorf("IsValidDeveloperVerificationStatus(%q) = %v, want %v", status, got, want)
		}
	}
}

// The transition table alone cannot see who owns a listing, so the ownership
// rule lives in ValidateMove: a developer's draft may not jump to active.
func TestValidateMoveOwnershipRule(t *testing.T) {
	dev := uuid.New()

	if err := (&Property{Status: PropertyStatusDraft}).ValidateMove(PropertyStatusActive); err != nil {
		t.Fatalf("platform-owned draft should publish directly: %v", err)
	}
	if !(&Property{Status: PropertyStatusDraft}).CanPublishWithoutReview() {
		t.Error("platform-owned draft should be publishable without review")
	}

	devDraft := &Property{Status: PropertyStatusDraft, DeveloperID: &dev}
	if devDraft.CanPublishWithoutReview() {
		t.Error("a developer-owned draft must not be publishable without review")
	}
	if err := devDraft.ValidateMove(PropertyStatusActive); err == nil {
		t.Error("a developer-owned draft must not move straight to active")
	} else if !errors.Is(err, ErrPropertyTransition) {
		t.Fatalf("ownership refusal should wrap ErrPropertyTransition, got %v", err)
	}
	// The same draft may still submit for review.
	if err := devDraft.ValidateMove(PropertyStatusSubmitted); err != nil {
		t.Fatalf("a developer's draft should submit for review: %v", err)
	}

	approved := &Property{Status: PropertyStatusApproved, DeveloperID: &dev}
	if err := approved.ValidateMove(PropertyStatusActive); err != nil {
		t.Fatalf("an approved developer listing should publish: %v", err)
	}

	submitted := &Property{Status: PropertyStatusSubmitted, DeveloperID: &dev}
	if err := submitted.ValidateMove(PropertyStatusActive); err == nil {
		t.Error("submitted must be reviewed before it is published")
	}
}

func TestNextPropertyStatuses(t *testing.T) {
	next := NextPropertyStatuses(PropertyStatusInReview)
	if len(next) != 3 {
		t.Fatalf("in_review should offer 3 moves, got %v", next)
	}
	// The returned slice must be a copy: mutating it must not rewrite the table.
	next[0] = "hacked"
	if NextPropertyStatuses(PropertyStatusInReview)[0] == "hacked" {
		t.Fatal("NextPropertyStatuses leaks the internal transition table")
	}
	if got := NextPropertyStatuses(PropertyStatusCompleted); got != nil {
		t.Errorf("completed is terminal, got %v", got)
	}
	if got := NextPropertyStatuses("nonsense"); got != nil {
		t.Errorf("unknown status has no moves, got %v", got)
	}
}
