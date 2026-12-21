package handlers

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/mannykings2/propvest-backend/internal/dto"
	"github.com/mannykings2/propvest-backend/internal/response"
	"github.com/mannykings2/propvest-backend/internal/services"
)

type WalletHandler struct {
	walletService services.WalletService
}

func NewWalletHandler(walletService services.WalletService) *WalletHandler {
	return &WalletHandler{
		walletService: walletService,
	}
}

func (h *WalletHandler) GetWallet(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil {
		response.Error(c, http.StatusUnauthorized, "Unauthorized")
		return
	}

	wallet, err := h.walletService.GetWallet(c.Request.Context(), userID)
	if err != nil {
		h.handleError(c, err)
		return
	}

	response.Success(c, wallet)
}

func (h *WalletHandler) InitiateDeposit(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil {
		response.Error(c, http.StatusUnauthorized, "Unauthorized")
		return
	}

	var req dto.DepositRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ValidationError(c, err)
		return
	}

	result, err := h.walletService.InitiateDeposit(
		c.Request.Context(),
		userID,
		req.Amount,
		c.GetHeader("Idempotency-Key"),
	)
	if err != nil {
		h.handleError(c, err)
		return
	}

	response.Success(c, result)
}

func (h *WalletHandler) RequestWithdrawal(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil {
		response.Error(c, http.StatusUnauthorized, "Unauthorized")
		return
	}

	var req dto.WithdrawRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ValidationError(c, err)
		return
	}

	transaction, err := h.walletService.InitiateWithdrawal(c.Request.Context(), userID, req)
	if err != nil {
		h.handleError(c, err)
		return
	}

	response.SuccessWithMessage(c, http.StatusOK, "Withdrawal initiated successfully", transaction)
}

func (h *WalletHandler) GetTransactions(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil {
		response.Error(c, http.StatusUnauthorized, "Unauthorized")
		return
	}

	txType := c.Query("type")
	status := c.Query("status")

	page, err := strconv.Atoi(c.DefaultQuery("page", "1"))
	if err != nil || page < 1 {
		page = 1
	}

	limit, err := strconv.Atoi(c.DefaultQuery("limit", "20"))
	if err != nil || limit < 1 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	transactions, total, err := h.walletService.GetTransactionHistory(
		c.Request.Context(),
		userID,
		txType,
		status,
		page,
		limit,
	)
	if err != nil {
		h.handleError(c, err)
		return
	}

	pages := (total + int64(limit) - 1) / int64(limit)

	result := map[string]interface{}{
		"transactions": transactions,
		"total":        total,
		"page":         page,
		"limit":        limit,
		"pages":        pages,
	}

	response.Success(c, result)
}

func (h *WalletHandler) HandleWebhook(c *gin.Context) {
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Failed to read request body")
		return
	}

	signature := c.GetHeader("X-Paystack-Signature")
	if signature == "" {
		signature = c.GetHeader("X-Mock-Signature")
		if signature == "" {
			response.Error(c, http.StatusBadRequest, "Missing signature header")
			return
		}
	}

	if !h.walletService.VerifyWebhookSignature(signature, body) {
		response.Error(c, http.StatusBadRequest, "Invalid signature")
		return
	}

	var payload map[string]interface{}
	if err := json.Unmarshal(body, &payload); err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	data, ok := payload["data"].(map[string]interface{})
	if !ok {
		response.Error(c, http.StatusBadRequest, "Invalid webhook payload structure")
		return
	}

	reference, ok := data["reference"].(string)
	if !ok || reference == "" {
		response.Error(c, http.StatusBadRequest, "Missing payment reference in webhook")
		return
	}

	if err := h.walletService.CreditFromPaymentReference(c.Request.Context(), reference, body); err != nil {
		h.handleError(c, err)
		return
	}

	response.Success(c, gin.H{"message": "Webhook processed successfully"})
}

// HandleWebhookTest is a TEST-ONLY endpoint that bypasses signature verification
// WARNING: This should NEVER be exposed in production
func (h *WalletHandler) HandleWebhookTest(c *gin.Context) {
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Failed to read request body")
		return
	}

	var payload map[string]interface{}
	if err := json.Unmarshal(body, &payload); err != nil {
		response.Error(c, http.StatusBadRequest, "Invalid JSON payload")
		return
	}

	data, ok := payload["data"].(map[string]interface{})
	if !ok {
		response.Error(c, http.StatusBadRequest, "Invalid webhook payload structure")
		return
	}

	reference, ok := data["reference"].(string)
	if !ok || reference == "" {
		response.Error(c, http.StatusBadRequest, "Missing payment reference in webhook")
		return
	}

	// TEST MODE: bypass external provider verification
	if err := h.walletService.CreditFromPaymentReferenceTest(c.Request.Context(), reference, body); err != nil {
		h.handleError(c, err)
		return
	}

	response.Success(c, gin.H{"message": "Webhook processed successfully"})
}

func (h *WalletHandler) ListBanks(c *gin.Context) {
	banks := h.walletService.ListBanks()
	response.Success(c, gin.H{"banks": banks})
}

func (h *WalletHandler) VerifyAccount(c *gin.Context) {
	var req dto.VerifyAccountRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ValidationError(c, err)
		return
	}

	result, err := h.walletService.VerifyAccount(c.Request.Context(), req)
	if err != nil {
		h.handleError(c, err)
		return
	}

	response.Success(c, result)
}

func (h *WalletHandler) TransferEarnings(c *gin.Context) {
	userID, err := getUserIDFromContext(c)
	if err != nil {
		response.Error(c, http.StatusUnauthorized, "Unauthorized")
		return
	}

	var req struct {
		Amount int64 `json:"amount_kobo" binding:"required,gt=0"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		response.ValidationError(c, err)
		return
	}

	wallet, err := h.walletService.TransferEarnings(c.Request.Context(), userID, req.Amount)
	if err != nil {
		h.handleError(c, err)
		return
	}

	response.SuccessWithMessage(c, http.StatusOK, "Earnings transferred successfully", wallet)
}

func (h *WalletHandler) handleError(c *gin.Context, err error) {
	response.Error(c, err)
}

func (h *WalletHandler) HandleDepositCallback(c *gin.Context) {
	reference := c.Query("reference")
	if reference == "" {
		reference = c.Query("trxref")
	}
	if reference == "" {
		c.Data(http.StatusBadRequest, "text/html; charset=utf-8", []byte(`
			<!DOCTYPE html>
			<html>
			<head><title>Payment Error</title></head>
			<body>
				<h1>Payment Error</h1>
				<p>Invalid payment reference. Please contact support.</p>
			</body>
			</html>
		`))
		return
	}

	c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(`
		<!DOCTYPE html>
		<html>
		<head><title>Payment Successful</title></head>
		<body>
			<h1>Payment Successful</h1>
			<p>Your payment has been received and your wallet will be credited shortly.</p>
		</body>
		</html>
	`))
}

func (h *WalletHandler) HandleTransferWebhook(c *gin.Context) {
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		response.Error(c, http.StatusBadRequest, "Failed to read request body")
		return
	}

	signature := c.GetHeader("X-Paystack-Signature")
	if !h.walletService.VerifyWebhookSignature(signature, body) {
		response.Error(c, http.StatusBadRequest, "Invalid signature")
		return
	}

	response.Success(c, gin.H{"message": "Webhook received"})
}
