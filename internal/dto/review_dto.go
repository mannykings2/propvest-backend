package dto

import (
	"time"

	"github.com/google/uuid"
	"github.com/mannykings2/propvest-backend/internal/models"
)

// DeveloperFilterRequest is the admin verification queue's query string.
type DeveloperFilterRequest struct {
	Status   string `form:"status" binding:"omitempty,oneof=pending verified suspended rejected"`
	Search   string `form:"search" binding:"omitempty,max=200"`
	Page     int    `form:"page" binding:"omitempty,min=1"`
	PageSize int    `form:"page_size" binding:"omitempty,min=1,max=100"`
}

// DeveloperAdminResponse is the admin view of a developer organisation.
//
// Unlike the portal's DeveloperProfileResponse this includes the reviewer's
// Notes and who verified the organisation: an admin deciding on a partner needs
// the previous reviewer's reasoning, and the partner does not.
type DeveloperAdminResponse struct {
	ID                 uuid.UUID  `json:"id"`
	UserID             uuid.UUID  `json:"user_id"`
	OrganizationName   string     `json:"organization_name"`
	RegistrationNumber *string    `json:"registration_number,omitempty"`
	ContactEmail       string     `json:"contact_email"`
	ContactPhone       *string    `json:"contact_phone,omitempty"`
	Country            string     `json:"country"`
	VerificationStatus string     `json:"verification_status"`
	VerifiedAt         *time.Time `json:"verified_at,omitempty"`
	VerifiedBy         *uuid.UUID `json:"verified_by,omitempty"`
	Notes              *string    `json:"notes,omitempty"`
	CanSubmitListings  bool       `json:"can_submit_listings"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

// ToDeveloperAdminResponse maps a developer organisation to the admin DTO.
func ToDeveloperAdminResponse(d *models.Developer) *DeveloperAdminResponse {
	if d == nil {
		return nil
	}
	return &DeveloperAdminResponse{
		ID:                 d.ID,
		UserID:             d.UserID,
		OrganizationName:   d.OrganizationName,
		RegistrationNumber: d.RegistrationNumber,
		ContactEmail:       d.ContactEmail,
		ContactPhone:       d.ContactPhone,
		Country:            d.Country,
		VerificationStatus: d.VerificationStatus,
		VerifiedAt:         d.VerifiedAt,
		VerifiedBy:         d.VerifiedBy,
		Notes:              d.Notes,
		CanSubmitListings:  d.CanSubmitListings(),
		CreatedAt:          d.CreatedAt,
		UpdatedAt:          d.UpdatedAt,
	}
}

// DeveloperListResponse is the paginated verification queue.
type DeveloperListResponse struct {
	Developers []*DeveloperAdminResponse `json:"developers"`
	Pagination PaginationMetadata        `json:"pagination"`
}

// DeveloperVerificationRequest is an admin's verification decision. Notes are
// stored on the organisation and are the only channel that explains a
// suspension or rejection to the partner, so they should say something useful.
type DeveloperVerificationRequest struct {
	Decision string `json:"decision" binding:"required,oneof=verified suspended rejected"`
	Notes    string `json:"notes" binding:"omitempty,max=2000"`
}

// ReviewDecisionRequest is the admin's decision on a listing under review.
//
// A reason is required for all three decisions — including approval. It becomes
// the status-history reason, which is what the developer reads on their listing
// and what an auditor reads later; "approved" with no explanation is not a
// review, it is a rubber stamp.
type ReviewDecisionRequest struct {
	Decision string `json:"decision" binding:"required,oneof=approve request_changes reject"`
	Reason   string `json:"reason" binding:"required,min=5,max=2000"`
}

// AssignOwnerRequest sets (or clears) the developer that owns a listing.
// A null developer_id hands the listing back to the platform.
type AssignOwnerRequest struct {
	DeveloperID *uuid.UUID `json:"developer_id"`
}
