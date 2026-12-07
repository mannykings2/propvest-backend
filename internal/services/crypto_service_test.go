package services

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/mannykings2/propvest-backend/internal/config"
	"github.com/mannykings2/propvest-backend/internal/dto"
	"github.com/mannykings2/propvest-backend/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCryptoDepositJSONUserSummary checks the wire contract, not just the struct:
// admin rows carry a nested user object, per-user rows omit the key entirely
// (the DTO field is omitempty and stays nil without the admin preload).
func TestCryptoDepositJSONUserSummary(t *testing.T) {
	svc := &cryptoService{cfg: &config.Config{CryptoConfirmations: 3}}

	userID := uuid.New()
	now := time.Now().UTC()

	base := func(txHash string) *models.CryptoDeposit {
		return &models.CryptoDeposit{
			ID:            uuid.New(),
			Network:       "sepolia",
			Address:       "0x9f2C000000000000000000000000000000004aE1",
			Asset:         "USDC",
			TxHash:        txHash,
			LogIndex:      0,
			BlockNumber:   5123456,
			AmountUnits:   "20000000",
			UsdcAmount:    "20",
			KoboCredited:  2000,
			Confirmations: 3,
			Status:        models.CryptoDepositCredited,
			TestMode:      true,
			CreatedAt:     now,
			UpdatedAt:     now,
		}
	}

	// Admin queue row: repository preloaded User => identity projected.
	adminDeposit := base("0xaaa1")
	adminDeposit.User = models.User{ID: userID, FullName: "Ada Obi", Email: "ada@example.com"}

	// Per-user history row: no preload, User stays the zero value.
	userDeposit := base("0xbbb1")

	adminJSON, err := json.Marshal(svc.toResponse(adminDeposit))
	require.NoError(t, err)
	userJSON, err := json.Marshal(svc.toResponse(userDeposit))
	require.NoError(t, err)

	var adminRow map[string]any
	require.NoError(t, json.Unmarshal(adminJSON, &adminRow))
	rawUser, ok := adminRow["user"].(map[string]any)
	require.True(t, ok, "admin row JSON must include a user object: %s", adminJSON)
	assert.Equal(t, userID.String(), rawUser["id"])
	assert.Equal(t, "Ada Obi", rawUser["full_name"])
	assert.Equal(t, "ada@example.com", rawUser["email"])
	assert.Equal(t, "https://sepolia.etherscan.io/tx/0xaaa1", adminRow["explorer_url"])

	var userRow map[string]any
	require.NoError(t, json.Unmarshal(userJSON, &userRow))
	_, hasUser := userRow["user"]
	assert.False(t, hasUser, "user row JSON must omit the user key: %s", userJSON)
	assert.NotContains(t, string(userJSON), `"user"`)
	// The row itself is still complete — only the identity is withheld.
	assert.Equal(t, "0xbbb1", userRow["tx_hash"])
	assert.Equal(t, "credited", userRow["status"])

	// Same contract inside the paginated envelope both endpoints return.
	listJSON, err := json.Marshal(dto.CryptoDepositListResponse{
		Deposits: []dto.CryptoDepositResponse{svc.toResponse(adminDeposit), svc.toResponse(userDeposit)},
		Total:    2,
		Page:     1,
		PageSize: 20,
	})
	require.NoError(t, err)

	var envelope struct {
		Deposits []map[string]any `json:"deposits"`
	}
	require.NoError(t, json.Unmarshal(listJSON, &envelope))
	require.Len(t, envelope.Deposits, 2)
	assert.Contains(t, envelope.Deposits[0], "user")
	assert.NotContains(t, envelope.Deposits[1], "user")
}
