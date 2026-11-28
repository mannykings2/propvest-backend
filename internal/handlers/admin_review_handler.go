package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/mannykings2/propvest-backend/internal/dto"
	"github.com/mannykings2/propvest-backend/internal/response"
	"github.com/mannykings2/propvest-backend/internal/services"
)

// AdminReviewHandler serves the admin side of the developer programme: the
// verification queue, listing decisions, and ownership.
//
// The review queue itself needs no endpoint — a submitted listing is simply
// GET /admin/properties?status=submitted, which already exists and already
// returns every status to an admin.
//
// Writes pass auditContext(c) rather than the bare request context so the audit
// rows carry the request id, IP and user agent.
type AdminReviewHandler struct {
	review services.ReviewService
}

// NewAdminReviewHandler creates a new admin review handler instance.
func NewAdminReviewHandler(review services.ReviewService) *AdminReviewHandler {
	return &AdminReviewHandler{review: review}
}

// ListDevelopers handles GET /api/v1/admin/developers
//
// Query parameters: status, search, page, page_size.
func (h *AdminReviewHandler) ListDevelopers(c *gin.Context) {
	var filter dto.DeveloperFilterRequest
	if err := c.ShouldBindQuery(&filter); err != nil {
		response.ValidationError(c, err)
		return
	}

	result, err := h.review.ListDevelopers(c.Request.Context(), filter)
	if err != nil {
		respondServiceError(c, err)
		return
	}

	response.SuccessWithMessage(c, http.StatusOK, "Developers retrieved successfully", result)
}

// GetDeveloper handles GET /api/v1/admin/developers/:id
func (h *AdminReviewHandler) GetDeveloper(c *gin.Context) {
	developerID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid developer ID format")
		return
	}

	result, err := h.review.GetDeveloper(c.Request.Context(), developerID)
	if err != nil {
		respondServiceError(c, err)
		return
	}

	response.SuccessWithMessage(c, http.StatusOK, "Developer retrieved successfully", result)
}

// SetDeveloperVerification handles POST /api/v1/admin/developers/:id/verification
//
// Body: {"decision": "verified" | "suspended" | "rejected", "notes": "..."}
//
// A verified organisation may create and submit listings; suspending or
// rejecting withdraws that ability without touching the listings it already
// published.
func (h *AdminReviewHandler) SetDeveloperVerification(c *gin.Context) {
	adminID, err := getUserIDFromContext(c)
	if err != nil {
		response.Error(c, http.StatusUnauthorized, "Unauthorized")
		return
	}

	developerID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid developer ID format")
		return
	}

	var req dto.DeveloperVerificationRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ValidationError(c, err)
		return
	}

	result, err := h.review.SetDeveloperVerification(auditContext(c), adminID, developerID, req)
	if err != nil {
		respondServiceError(c, err)
		return
	}

	response.SuccessWithMessage(c, http.StatusOK, "Developer verification updated", result)
}

// ReviewListing handles POST /api/v1/admin/properties/:id/review
//
// Body: {"decision": "approve" | "request_changes" | "reject", "reason": "..."}
//
// A submitted listing is taken up for review and decided in one transaction, so
// the history shows both moves. A reason is required for every decision.
func (h *AdminReviewHandler) ReviewListing(c *gin.Context) {
	adminID, err := getUserIDFromContext(c)
	if err != nil {
		response.Error(c, http.StatusUnauthorized, "Unauthorized")
		return
	}

	propertyID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid property ID format")
		return
	}

	var req dto.ReviewDecisionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ValidationError(c, err)
		return
	}

	result, err := h.review.ReviewListing(auditContext(c), adminID, propertyID, req)
	if err != nil {
		respondServiceError(c, err)
		return
	}

	response.SuccessWithMessage(c, http.StatusOK, "Review recorded", result)
}

// AssignOwner handles PATCH /api/v1/admin/properties/:id/owner
//
// Body: {"developer_id": "<uuid>"} to assign, {"developer_id": null} to hand the
// listing back to the platform. Only a verified organisation may own listings.
func (h *AdminReviewHandler) AssignOwner(c *gin.Context) {
	adminID, err := getUserIDFromContext(c)
	if err != nil {
		response.Error(c, http.StatusUnauthorized, "Unauthorized")
		return
	}

	propertyID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid property ID format")
		return
	}

	var req dto.AssignOwnerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ValidationError(c, err)
		return
	}

	result, err := h.review.AssignOwner(auditContext(c), adminID, propertyID, req.DeveloperID)
	if err != nil {
		respondServiceError(c, err)
		return
	}

	response.SuccessWithMessage(c, http.StatusOK, "Listing owner updated", result)
}
