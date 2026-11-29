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

// DeveloperUpdatePropertyRequest is the body of PATCH /developer/properties/:id.
//
// It carries only the details a partner may correct. featured, verified and
// trending are deliberately absent: they are the platform's editorial
// decisions, so there is no field for a request body to set them with — the
// same rule the create path enforces by stripping them.
type DeveloperUpdatePropertyRequest struct {
	Title        *string `json:"title,omitempty" binding:"omitempty,min=5,max=200"`
	Description  *string `json:"description,omitempty" binding:"omitempty,min=50,max=5000"`
	PropertyType *string `json:"property_type,omitempty" binding:"omitempty,oneof=residential commercial land"`

	// Location
	Address   *string  `json:"address,omitempty" binding:"omitempty,min=10,max=500"`
	City      *string  `json:"city,omitempty" binding:"omitempty,min=2,max=100"`
	State     *string  `json:"state,omitempty" binding:"omitempty,min=2,max=100"`
	Country   *string  `json:"country,omitempty" binding:"omitempty,min=2,max=100"`
	Latitude  *float64 `json:"latitude,omitempty" binding:"omitempty,min=-90,max=90"`
	Longitude *float64 `json:"longitude,omitempty" binding:"omitempty,min=-180,max=180"`

	// Financial details (all amounts in kobo)
	TargetAmount      *int64   `json:"target_amount,omitempty" binding:"omitempty,gt=0"`
	MinimumInvestment *int64   `json:"minimum_investment,omitempty" binding:"omitempty,gt=0"`
	UnitPrice         *int64   `json:"unit_price,omitempty" binding:"omitempty,gt=0"`
	TotalUnits        *int64   `json:"total_units,omitempty" binding:"omitempty,gt=0"`
	ROIPercent        *float64 `json:"roi_percent,omitempty" binding:"omitempty,gt=0,lte=100"`

	// Investment period
	InvestmentDuration *int    `json:"investment_duration,omitempty" binding:"omitempty,gt=0,lte=120"` // months
	LaunchDate         *string `json:"launch_date,omitempty"`                                          // YYYY-MM-DD
	MaturityDate       *string `json:"maturity_date,omitempty"`                                        // YYYY-MM-DD
}

// DeveloperUploadDocumentRequest is the multipart body of
// POST /developer/properties/:id/documents.
//
// There is no is_public field on purpose: a partner's evidence is private, and
// making a document public is the platform's decision. The allowed types are
// the ones the property_documents CHECK constraint accepts — the wizard's three
// required documents are title_document, survey_plan and building_approval.
type DeveloperUploadDocumentRequest struct {
	DocumentType string `form:"document_type" binding:"required,oneof=title_document survey_plan building_approval certificate legal_document valuation other"`
	Title        string `form:"title" binding:"required,min=3,max=200"`
}

// ToUpdatePropertyRequest maps a portal edit onto the property service's update
// body, leaving the platform flags unset.
func (r DeveloperUpdatePropertyRequest) ToUpdatePropertyRequest() *UpdatePropertyRequest {
	return &UpdatePropertyRequest{
		Title:              r.Title,
		Description:        r.Description,
		PropertyType:       r.PropertyType,
		Address:            r.Address,
		City:               r.City,
		State:              r.State,
		Country:            r.Country,
		Latitude:           r.Latitude,
		Longitude:          r.Longitude,
		TargetAmount:       r.TargetAmount,
		MinimumInvestment:  r.MinimumInvestment,
		UnitPrice:          r.UnitPrice,
		TotalUnits:         r.TotalUnits,
		ROIPercent:         r.ROIPercent,
		InvestmentDuration: r.InvestmentDuration,
		LaunchDate:         r.LaunchDate,
		MaturityDate:       r.MaturityDate,
	}
}
