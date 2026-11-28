package models

import (
	"time"

	"github.com/google/uuid"
)

// Developer verification states. A developer may only submit listings once
// PropVest has verified the organisation; the other states exist so the review
// queue can express "we are still checking", "we stopped this partner" and
// "we refused this partner" without deleting the record.
const (
	DeveloperVerificationPending   = "pending"
	DeveloperVerificationVerified  = "verified"
	DeveloperVerificationSuspended = "suspended"
	DeveloperVerificationRejected  = "rejected"
)

// Developer is a property company that lists on PropVest (the developer portal).
//
// OWNERSHIP MODEL:
//   - One developers row per account today (`uq_developers_user`). Team
//     membership needs its own table rather than a shared login, so the
//     constraint is deliberate, not an oversight.
//   - properties.developer_id is the ONLY link between a listing and its owner.
//     A NULL there means platform-owned, which is what every listing created
//     before this migration is. Assigning an owner is an audited admin action;
//     a migration never guesses.
//   - Verification is the gate for creating or resubmitting listings
//     (CanSubmitListings). Suspension also withdraws that ability without
//     touching the listings already published.
type Developer struct {
	ID uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`

	// UserID is the account that signs in to the developer portal
	UserID uuid.UUID `gorm:"type:uuid;not null;uniqueIndex" json:"user_id"`

	// OrganizationName is the verified trading name shown to admins (and later
	// to investors on a listing, once a listing is public)
	OrganizationName string `gorm:"size:200;not null" json:"organization_name"`

	// RegistrationNumber is the company registration (CAC in Nigeria), kept as
	// text because registration formats differ by country
	RegistrationNumber *string `gorm:"size:80" json:"registration_number,omitempty"`

	ContactEmail string  `gorm:"size:255;not null" json:"contact_email"`
	ContactPhone *string `gorm:"size:32" json:"contact_phone,omitempty"`
	Country      string  `gorm:"size:100;not null;default:'Nigeria'" json:"country"`

	// VerificationStatus is one of the DeveloperVerification* constants.
	// Enforced by a database CHECK constraint.
	VerificationStatus string `gorm:"size:20;not null;default:'pending'" json:"verification_status"`

	// VerifiedAt / VerifiedBy record who accepted the organisation and when.
	// Both stay NULL until a decision is recorded.
	VerifiedAt *time.Time `json:"verified_at,omitempty"`
	VerifiedBy *uuid.UUID `gorm:"type:uuid" json:"verified_by,omitempty"`

	// Notes is the reviewer's free-text note (why suspended, what is missing)
	Notes *string `gorm:"type:text" json:"notes,omitempty"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// TableName specifies the table name for GORM.
func (Developer) TableName() string {
	return "developers"
}

// IsVerified reports whether the organisation has been approved.
func (d *Developer) IsVerified() bool {
	return d.VerificationStatus == DeveloperVerificationVerified
}

// CanSubmitListings is the single gate for "may this partner create or
// resubmit a listing". Only a verified organisation may: pending is still
// being checked, suspended is deliberately blocked, rejected has been refused.
func (d *Developer) CanSubmitListings() bool {
	return d.IsVerified()
}

// IsValidDeveloperVerificationStatus reports whether status is one this model
// and the database constraint both accept.
func IsValidDeveloperVerificationStatus(status string) bool {
	switch status {
	case DeveloperVerificationPending,
		DeveloperVerificationVerified,
		DeveloperVerificationSuspended,
		DeveloperVerificationRejected:
		return true
	}
	return false
}
