package dto

import (
	"time"

	"github.com/google/uuid"
	"github.com/mannykings2/propvest-backend/internal/models"
)

// DeveloperProfileResponse is the developer portal's view of its own
// organisation.
//
// It is an organisation, not a user profile: `can_submit_listings` is the same
// gate the service enforces, so the portal can disable its "new listing" button
// for the right reason (pending verification, suspension) instead of guessing
// from the status string.
type DeveloperProfileResponse struct {
	ID                 uuid.UUID  `json:"id"`
	OrganizationName   string     `json:"organization_name"`
	RegistrationNumber *string    `json:"registration_number,omitempty"`
	ContactEmail       string     `json:"contact_email"`
	ContactPhone       *string    `json:"contact_phone,omitempty"`
	Country            string     `json:"country"`
	VerificationStatus string     `json:"verification_status"`
	VerifiedAt         *time.Time `json:"verified_at,omitempty"`
	// The reviewer's Notes are deliberately absent here: they are internal
	// commentary (why an organisation was suspended, what evidence is missing)
	// and they belong to the admin DTO. A listing's review reason reaches the
	// developer through that listing's status history instead.
	CanSubmitListings bool      `json:"can_submit_listings"`
	CreatedAt         time.Time `json:"created_at"`
}

// ToDeveloperProfileResponse maps a developer organisation to the portal DTO.
func ToDeveloperProfileResponse(d *models.Developer) *DeveloperProfileResponse {
	if d == nil {
		return nil
	}
	return &DeveloperProfileResponse{
		ID:                 d.ID,
		OrganizationName:   d.OrganizationName,
		RegistrationNumber: d.RegistrationNumber,
		ContactEmail:       d.ContactEmail,
		ContactPhone:       d.ContactPhone,
		Country:            d.Country,
		VerificationStatus: d.VerificationStatus,
		VerifiedAt:         d.VerifiedAt,
		CanSubmitListings:  d.CanSubmitListings(),
		CreatedAt:          d.CreatedAt,
	}
}

// SubmitForReviewRequest is the note a developer attaches when sending a listing
// to review — most useful on a resubmission, where it should say what changed.
// It is stored as the status-history reason, so a reviewer reads it next to the
// move it explains.
type SubmitForReviewRequest struct {
	Note string `json:"note" binding:"omitempty,max=2000"`
}
