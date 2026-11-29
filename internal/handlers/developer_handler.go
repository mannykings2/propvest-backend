package handlers

import (
	"errors"
	"io"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/mannykings2/propvest-backend/internal/dto"
	"github.com/mannykings2/propvest-backend/internal/response"
	"github.com/mannykings2/propvest-backend/internal/services"
)

// DeveloperHandler handles the developer portal's API.
//
// SECURITY:
//   - The owner is the developer organisation of the token's user; no route
//     reads a developer id from the path or body.
//   - Routes are gated in routes.go with Auth + RequireDeveloper.
type DeveloperHandler struct {
	developerService services.DeveloperService
}

// NewDeveloperHandler creates a new developer handler instance.
func NewDeveloperHandler(developerService services.DeveloperService) *DeveloperHandler {
	return &DeveloperHandler{developerService: developerService}
}

// GetProfile handles GET /api/v1/developer/profile
//
// Returns the organisation owned by the signed-in account, including whether it
// may submit listings.
//
// Error responses:
//   - 403 Forbidden: the account has no developer organisation
func (h *DeveloperHandler) GetProfile(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil {
		response.Error(c, http.StatusUnauthorized, "Unauthorized")
		return
	}

	result, err := h.developerService.GetProfile(c.Request.Context(), userID)
	if err != nil {
		h.handleError(c, err)
		return
	}

	response.SuccessWithMessage(c, http.StatusOK, "Developer profile retrieved successfully", result)
}

// ListProperties handles GET /api/v1/developer/properties
//
// Lists only the signed-in developer's listings, in every status. Filters and
// pagination match the public listing endpoint.
func (h *DeveloperHandler) ListProperties(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil {
		response.Error(c, http.StatusUnauthorized, "Unauthorized")
		return
	}

	var filter dto.PropertyFilterRequest
	if err := c.ShouldBindQuery(&filter); err != nil {
		response.ValidationError(c, err)
		return
	}

	result, err := h.developerService.ListProperties(c.Request.Context(), userID, filter)
	if err != nil {
		h.handleError(c, err)
		return
	}

	response.SuccessWithMessage(c, http.StatusOK, "Developer properties retrieved successfully", result)
}

// GetProperty handles GET /api/v1/developer/properties/:id
//
// Returns one listing with its images, documents and status history — the
// history is where a developer reads the reviewer's reason.
//
// Error responses:
//   - 404 Not Found: no such listing, or it belongs to another developer
func (h *DeveloperHandler) GetProperty(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil {
		response.Error(c, http.StatusUnauthorized, "Unauthorized")
		return
	}

	propertyID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid property ID format")
		return
	}

	result, err := h.developerService.GetProperty(c.Request.Context(), userID, propertyID)
	if err != nil {
		h.handleError(c, err)
		return
	}

	response.SuccessWithMessage(c, http.StatusOK, "Property retrieved successfully", result)
}

// CreateProperty handles POST /api/v1/developer/properties
//
// Creates a draft listing owned by the signed-in developer. The portal never
// sets flags like verified/featured, and the service forces them off.
//
// Error responses:
//   - 403 Forbidden: organisation not verified to list
//   - 422 Unprocessable Entity: invalid listing
func (h *DeveloperHandler) CreateProperty(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil {
		response.Error(c, http.StatusUnauthorized, "Unauthorized")
		return
	}

	var req dto.CreatePropertyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ValidationError(c, err)
		return
	}

	result, err := h.developerService.CreateProperty(c.Request.Context(), userID, req)
	if err != nil {
		h.handleError(c, err)
		return
	}

	response.SuccessWithMessage(c, http.StatusCreated, "Property created successfully in draft status", result)
}

// SubmitForReview handles POST /api/v1/developer/properties/:id/submit
//
// Moves a draft (or a listing returned for changes) into the review queue.
//
// Error responses:
//   - 403 Forbidden: organisation not verified to list
//   - 404 Not Found: no such listing, or it belongs to another developer
//   - 409 Conflict: the listing is not in a state that may be submitted
func (h *DeveloperHandler) SubmitForReview(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil {
		response.Error(c, http.StatusUnauthorized, "Unauthorized")
		return
	}

	propertyID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid property ID format")
		return
	}

	// The note is optional; an empty body is a valid submission.
	var req dto.SubmitForReviewRequest
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		response.ValidationError(c, err)
		return
	}

	result, err := h.developerService.SubmitForReview(c.Request.Context(), userID, propertyID, req)
	if err != nil {
		h.handleError(c, err)
		return
	}

	response.SuccessWithMessage(c, http.StatusOK, "Property submitted for review", result)
}

// UpdateProperty handles PATCH /api/v1/developer/properties/:id
//
// Corrects a listing the signed-in developer owns, while it is a draft or has
// been returned for changes. The platform flags are not part of the body.
//
// Error responses:
//   - 403 Forbidden: the account has no developer organisation
//   - 404 Not Found: no such listing, or it belongs to another developer
//   - 409 Conflict: the listing is submitted or being reviewed, so it is frozen
//   - 422 Unprocessable Entity: the edit would break the listing's numbers
func (h *DeveloperHandler) UpdateProperty(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil {
		response.Error(c, http.StatusUnauthorized, "Unauthorized")
		return
	}

	propertyID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid property ID format")
		return
	}

	var req dto.DeveloperUpdatePropertyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ValidationError(c, err)
		return
	}

	result, err := h.developerService.UpdateProperty(c.Request.Context(), userID, propertyID, req)
	if err != nil {
		h.handleError(c, err)
		return
	}

	response.SuccessWithMessage(c, http.StatusOK, "Property updated successfully", result)
}

// WithdrawProperty handles POST /api/v1/developer/properties/:id/withdraw
//
// Returns a queued listing to draft so it leaves the review queue.
//
// Error responses:
//   - 403 Forbidden: the account has no developer organisation
//   - 404 Not Found: no such listing, or it belongs to another developer
//   - 409 Conflict: the listing is not in a state that can be withdrawn
func (h *DeveloperHandler) WithdrawProperty(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil {
		response.Error(c, http.StatusUnauthorized, "Unauthorized")
		return
	}

	propertyID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid property ID format")
		return
	}

	result, err := h.developerService.WithdrawProperty(c.Request.Context(), userID, propertyID)
	if err != nil {
		h.handleError(c, err)
		return
	}

	response.SuccessWithMessage(c, http.StatusOK, "Property withdrawn from review", result)
}

// UploadDocument handles POST /api/v1/developer/properties/:id/documents
//
// Attaches an evidence file (multipart form field "document") to a listing the
// signed-in developer owns. The document is stored private; only an admin can
// make one public.
//
// Error responses:
//   - 400 Bad Request: no file in the form
//   - 404 Not Found: no such listing, or it belongs to another developer
//   - 409 Conflict: the listing is submitted or being reviewed, so it is frozen
//   - 422 Unprocessable Entity: unsupported file type/size, or unknown document_type
func (h *DeveloperHandler) UploadDocument(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil {
		response.Error(c, http.StatusUnauthorized, "Unauthorized")
		return
	}

	propertyID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid property ID format")
		return
	}

	file, err := c.FormFile("document")
	if err != nil {
		response.Error(c, http.StatusBadRequest, "No document file provided")
		return
	}

	var req dto.DeveloperUploadDocumentRequest
	if err := c.ShouldBind(&req); err != nil {
		response.ValidationError(c, err)
		return
	}

	result, err := h.developerService.UploadDocument(c.Request.Context(), userID, propertyID, file, req)
	if err != nil {
		h.handleError(c, err)
		return
	}

	response.SuccessWithMessage(c, http.StatusCreated, "Document uploaded successfully", result)
}

// handleError maps developer service errors to HTTP status codes.
func (h *DeveloperHandler) handleError(c *gin.Context, err error) {
	respondServiceError(c, err)
}
