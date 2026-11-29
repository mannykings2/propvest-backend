package models

import (
	"errors"
	"fmt"
)

// Property lifecycle statuses.
//
// There are two lanes, and they are not interchangeable:
//
//	REVIEW LANE  draft → submitted → in_review → approved | changes_requested | rejected
//	MARKET LANE  active → funded → completed
//
// A developer's listing travels the review lane and only reaches `active` by an
// approval followed by publication. A platform-created listing may still go
// `draft → active` directly, which is the behaviour that already ships in the
// admin console; the developer API is what will expose only the reviewed path.
//
// `submitted → draft` and `changes_requested → draft` are withdrawals: the
// developer takes the listing back, and it leaves the review queue.
const (
	PropertyStatusDraft            = "draft"
	PropertyStatusSubmitted        = "submitted"
	PropertyStatusInReview         = "in_review"
	PropertyStatusChangesRequested = "changes_requested"
	PropertyStatusApproved         = "approved"
	PropertyStatusRejected         = "rejected"
	PropertyStatusActive           = "active"
	PropertyStatusFunded           = "funded"
	PropertyStatusCompleted        = "completed"
)

// ErrPropertyTransition is returned when a lifecycle move is not allowed.
// Callers can test it with errors.Is and return 409 rather than 500.
var ErrPropertyTransition = errors.New("property status transition not allowed")

// propertyTransitions is the ONLY place a lifecycle move is declared. Any new
// status must be added here, to the database CHECK constraint in migration
// 000039, and to property_lifecycle_test.go — the test reads the migration and
// fails if the two lists drift apart.
var propertyTransitions = map[string][]string{
	PropertyStatusDraft:            {PropertyStatusSubmitted, PropertyStatusActive},
	PropertyStatusSubmitted:        {PropertyStatusInReview, PropertyStatusChangesRequested, PropertyStatusRejected, PropertyStatusDraft},
	PropertyStatusInReview:         {PropertyStatusApproved, PropertyStatusChangesRequested, PropertyStatusRejected},
	PropertyStatusChangesRequested: {PropertyStatusSubmitted, PropertyStatusDraft},
	PropertyStatusApproved:         {PropertyStatusActive},
	PropertyStatusRejected:         {PropertyStatusDraft},
	PropertyStatusActive:           {PropertyStatusFunded, PropertyStatusCompleted},
	PropertyStatusFunded:           {PropertyStatusCompleted},
	PropertyStatusCompleted:        {},
}

// PropertyStatuses returns every status, in lifecycle order.
func PropertyStatuses() []string {
	return []string{
		PropertyStatusDraft,
		PropertyStatusSubmitted,
		PropertyStatusInReview,
		PropertyStatusChangesRequested,
		PropertyStatusApproved,
		PropertyStatusRejected,
		PropertyStatusActive,
		PropertyStatusFunded,
		PropertyStatusCompleted,
	}
}

// PublicPropertyStatuses returns the statuses a public listing query may show.
// Review-lane statuses are deliberately absent: a submitted listing is not an
// opportunity and must never appear in a public response.
func PublicPropertyStatuses() []string {
	return []string{PropertyStatusActive, PropertyStatusFunded, PropertyStatusCompleted}
}

// IsValidPropertyStatus reports whether status is a known lifecycle state.
func IsValidPropertyStatus(status string) bool {
	_, ok := propertyTransitions[status]
	return ok
}

// IsReviewPropertyStatus reports whether status belongs to the review lane,
// i.e. the listing is being prepared or decided on rather than marketed.
func IsReviewPropertyStatus(status string) bool {
	switch status {
	case PropertyStatusSubmitted,
		PropertyStatusInReview,
		PropertyStatusChangesRequested,
		PropertyStatusApproved,
		PropertyStatusRejected:
		return true
	}
	return false
}

// PropertyTransitionAllowed reports whether from → to is a declared move.
// An unknown status on either side is never allowed.
func PropertyTransitionAllowed(from, to string) bool {
	allowed, ok := propertyTransitions[from]
	if !ok {
		return false
	}
	for _, candidate := range allowed {
		if candidate == to {
			return true
		}
	}
	return false
}

// ValidatePropertyTransition returns nil when the move is allowed, and an error
// that wraps ErrPropertyTransition otherwise. The message names both statuses so
// an API can return it verbatim and an operator can act on it.
func ValidatePropertyTransition(from, to string) error {
	if !IsValidPropertyStatus(from) {
		return fmt.Errorf("%w: unknown current status %q", ErrPropertyTransition, from)
	}
	if !IsValidPropertyStatus(to) {
		return fmt.Errorf("%w: unknown target status %q", ErrPropertyTransition, to)
	}
	if PropertyTransitionAllowed(from, to) {
		return nil
	}
	return fmt.Errorf("%w: %s → %s", ErrPropertyTransition, from, to)
}

// NextPropertyStatuses lists the moves available from status (nil when terminal
// or unknown), so a UI can show exactly the actions the server will accept.
func NextPropertyStatuses(from string) []string {
	allowed := propertyTransitions[from]
	if len(allowed) == 0 {
		return nil
	}
	out := make([]string, len(allowed))
	copy(out, allowed)
	return out
}

// IsReviewLane reports whether this property is in the review lane.
func (p *Property) IsReviewLane() bool {
	return IsReviewPropertyStatus(p.Status)
}

// CanSubmitForReview reports whether the owner may (re)submit this listing.
// Approval, review and rejection are decisions, not submissions, so they are
// not included.
func (p *Property) CanSubmitForReview() bool {
	return p.Status == PropertyStatusDraft || p.Status == PropertyStatusChangesRequested
}

// CanEditDetails reports whether the owner may still change the listing's
// details: before it is submitted, or after a reviewer sends it back. A listing
// that is under review is frozen, so the reviewer decides on the version that
// was sent rather than one edited underneath them. The statuses match
// CanSubmitForReview, but the two mean different things.
func (p *Property) CanEditDetails() bool {
	return p.Status == PropertyStatusDraft || p.Status == PropertyStatusChangesRequested
}

// IsApproved reports whether the listing has been approved but not yet published.
func (p *Property) IsApproved() bool {
	return p.Status == PropertyStatusApproved
}

// CanPublishWithoutReview reports whether this listing may take the
// draft → active shortcut. Only platform-owned listings may: a developer-owned
// draft has to pass submitted → in_review → approved first, or the review queue
// is decoration.
func (p *Property) CanPublishWithoutReview() bool {
	return p.DeveloperID == nil
}

// ValidateMove applies the lifecycle table to this property *and* the ownership
// rule that goes with it. Callers should prefer this over the bare
// ValidatePropertyTransition, which cannot see who owns the listing.
func (p *Property) ValidateMove(to string) error {
	if err := ValidatePropertyTransition(p.Status, to); err != nil {
		return err
	}
	if to == PropertyStatusActive && p.Status == PropertyStatusDraft && !p.CanPublishWithoutReview() {
		return fmt.Errorf("%w: a developer-owned listing must be approved before it can be published", ErrPropertyTransition)
	}
	return nil
}
