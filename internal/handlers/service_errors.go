package handlers

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	apperrors "github.com/mannykings2/propvest-backend/internal/errors"
	"github.com/mannykings2/propvest-backend/internal/logger"
	"github.com/mannykings2/propvest-backend/internal/response"
)

// respondServiceError maps a service-layer error to the API's error envelope.
//
// This is the single mapper for the developer-portal and review-queue handlers.
// The older handlers still carry their own copies; they are deliberately left
// alone here, because rewriting six working mappers to save a few lines is a
// bigger risk than the duplication they carry.
//
// STATUS MAPPING:
//
//	not_found            → 404 (with the service's message: a listing and a
//	                       developer both use it, and the message disambiguates)
//	validation_error     → 422
//	business_logic_error → 422 (the request was well-formed, the state said no)
//	conflict             → 409 (a lifecycle move that is not allowed right now)
//	forbidden            → 403 (the message is safe to show: it explains the
//	                       missing organisation or unverified status)
//	upload_error         → 400
//	anything else        → 500, logged, without leaking the internal error
func respondServiceError(c *gin.Context, err error) {
	var appErr *apperrors.AppError
	if errors.As(err, &appErr) {
		switch appErr.Code {
		case "validation_error", "business_logic_error":
			response.Error(c, http.StatusUnprocessableEntity, appErr.Message)
		case "conflict":
			response.Error(c, http.StatusConflict, appErr.Message)
		case "not_found":
			response.Error(c, http.StatusNotFound, appErr.Message)
		case "forbidden":
			response.Error(c, http.StatusForbidden, appErr.Message)
		case "unauthorized":
			response.Error(c, http.StatusUnauthorized, "Unauthorized")
		case "upload_error":
			response.Error(c, http.StatusBadRequest, appErr.Message)
		default:
			logger.Error("unmapped application error", "error", err, "code", appErr.Code)
			response.Error(c, http.StatusInternalServerError, "Internal server error")
		}
		return
	}

	switch {
	case errors.Is(err, apperrors.ErrPropertyNotFound):
		response.Error(c, http.StatusNotFound, "Property not found")
	case errors.Is(err, apperrors.ErrUserNotFound):
		response.Error(c, http.StatusNotFound, "User not found")
	case errors.Is(err, apperrors.ErrValidationFailed):
		response.Error(c, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, apperrors.ErrUnauthorized):
		response.Error(c, http.StatusUnauthorized, "Unauthorized")
	case errors.Is(err, apperrors.ErrForbidden):
		response.Error(c, http.StatusForbidden, err.Error())
	default:
		logger.Error("unhandled service error", "error", err)
		response.Error(c, http.StatusInternalServerError, "Internal server error")
	}
}
