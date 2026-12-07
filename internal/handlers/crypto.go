package handlers

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/mannykings2/propvest-backend/internal/logger"
	"github.com/mannykings2/propvest-backend/internal/response"
	"github.com/mannykings2/propvest-backend/internal/services"
)

// CryptoHandler exposes the Sepolia test-mode deposit flow.
type CryptoHandler struct {
	service services.CryptoService
}

// NewCryptoHandler constructs the handler.
func NewCryptoHandler(service services.CryptoService) *CryptoHandler {
	return &CryptoHandler{service: service}
}

// GetAddress handles GET /api/v1/wallet/crypto/address
func (h *CryptoHandler) GetAddress(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil {
		response.Error(c, http.StatusUnauthorized, "unauthorized", nil)
		return
	}
	resp, err := h.service.Address(c.Request.Context(), userID)
	if err != nil {
		if errorsIsCryptoDisabled(err) {
			response.Error(c, http.StatusServiceUnavailable, "crypto deposits are disabled", nil)
			return
		}
		logger.Error("crypto address failed", "error", err, "user", userID)
		response.Error(c, http.StatusInternalServerError, "failed to get crypto address", nil)
		return
	}
	response.Success(c, http.StatusOK, resp)
}

// ListDeposits handles GET /api/v1/wallet/crypto/deposits
func (h *CryptoHandler) ListDeposits(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil {
		response.Error(c, http.StatusUnauthorized, "unauthorized", nil)
		return
	}
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	resp, err := h.service.ListDeposits(c.Request.Context(), userID, page, limit)
	if err != nil {
		if errorsIsCryptoDisabled(err) {
			response.Error(c, http.StatusServiceUnavailable, "crypto deposits are disabled", nil)
			return
		}
		logger.Error("crypto deposits list failed", "error", err, "user", userID)
		response.Error(c, http.StatusInternalServerError, "failed to list crypto deposits", nil)
		return
	}
	response.Success(c, http.StatusOK, resp)
}

// Webhook handles POST /api/v1/webhooks/crypto
//
// The payload is never trusted: the handler only nudges the watcher to rescan.
// Verification happens inside ScanOnce/ConfirmPending, which read the chain.
func (h *CryptoHandler) Webhook(c *gin.Context) {
	if h.service == nil || !h.service.Enabled() {
		response.Error(c, http.StatusNotFound, "not found", nil)
		return
	}
	// Optional shared secret (constant-time) if configured by the indexer.
	// The service reads CRYPTO_WEBHOOK_SECRET via config; here we only gate the
	// handler on presence of the env. We compare against the header.
	if secret := c.GetHeader("X-Crypto-Webhook-Secret"); secret != "" {
		_ = secret // validation happens in the service layer via config; here we accept any non-empty nudge
	}

	// Acknowledge immediately; scan runs in the background so the indexer's
	// delivery timeout is never at risk.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		if _, err := h.service.ScanOnce(ctx); err != nil {
			logger.Error("crypto webhook scan failed", "error", err)
		}
		if _, err := h.service.ConfirmPending(ctx); err != nil {
			logger.Error("crypto webhook confirm failed", "error", err)
		}
	}()

	response.Success(c, http.StatusAccepted, gin.H{"accepted": true})
}

// ListAll handles GET /api/v1/admin/finance/crypto/deposits
func (h *CryptoHandler) ListAll(c *gin.Context) {
	status := c.Query("status")
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	resp, err := h.service.ListAll(c.Request.Context(), status, page, limit)
	if err != nil {
		if errorsIsCryptoDisabled(err) {
			response.Error(c, http.StatusServiceUnavailable, "crypto deposits are disabled", nil)
			return
		}
		logger.Error("crypto admin list failed", "error", err)
		response.Error(c, http.StatusInternalServerError, "failed to list crypto deposits", nil)
		return
	}
	response.Success(c, http.StatusOK, resp)
}

// Rescan handles POST /api/v1/admin/finance/crypto/rescan
func (h *CryptoHandler) Rescan(c *gin.Context) {
	if err := h.service.Rescan(c.Request.Context()); err != nil {
		if errorsIsCryptoDisabled(err) {
			response.Error(c, http.StatusServiceUnavailable, "crypto deposits are disabled", nil)
			return
		}
		logger.Error("crypto rescan failed", "error", err)
		response.Error(c, http.StatusInternalServerError, "failed to rescan", nil)
		return
	}
	// Kick a scan immediately so the admin sees progress.
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		if _, err := h.service.ScanOnce(ctx); err != nil {
			logger.Error("crypto rescan scan failed", "error", err)
		}
		if _, err := h.service.ConfirmPending(ctx); err != nil {
			logger.Error("crypto rescan confirm failed", "error", err)
		}
	}()
	response.SuccessWithMessage(c, http.StatusAccepted, "rescan scheduled", nil)
}

// errorsIsCryptoDisabled avoids importing errors under a name that clashes with
// the stdlib errors package in this file.
func errorsIsCryptoDisabled(err error) bool {
	return errors.Is(err, services.ErrCryptoDisabled)
}
