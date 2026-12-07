package dto

import (
	"time"

	"github.com/google/uuid"
)

// CryptoAddressResponse is what the Add Funds screen renders for the crypto
// tab: the address to send test USDC to, and the peg the credit will use.
type CryptoAddressResponse struct {
	Network       string `json:"network"`
	ChainID       int64  `json:"chain_id"`
	Address       string `json:"address"`
	Asset         string `json:"asset"`
	TokenContract string `json:"token_contract"`
	Decimals      int    `json:"decimals"`
	Confirmations int    `json:"confirmations"`

	MinDepositUSDC string `json:"min_deposit_usdc"`
	MaxDepositUSDC string `json:"max_deposit_usdc"`
	// KoboPerUSDC is the fixed test peg. It is exposed so the UI can show the
	// naira equivalent BEFORE the user sends anything.
	KoboPerUSDC int64 `json:"kobo_per_usdc"`

	TestMode bool   `json:"test_mode"`
	Notice   string `json:"notice"`
}

// CryptoDepositResponse is one observed on-chain transfer, from the user's point
// of view. Status walks pending -> confirmed -> credited (or ignored/orphaned).
type CryptoDepositResponse struct {
	ID      uuid.UUID `json:"id"`
	Network string    `json:"network"`
	Asset   string    `json:"asset"`
	Address string    `json:"address"`

	TxHash      string `json:"tx_hash"`
	LogIndex    int    `json:"log_index"`
	BlockNumber int64  `json:"block_number"`

	UsdcAmount    string `json:"usdc_amount"`
	KoboCredited  int64  `json:"kobo_credited"`
	Confirmations int    `json:"confirmations"`
	// RequiredConfirmations lets the UI say "2 of 3 confirmations" without
	// hardcoding the threshold.
	RequiredConfirmations int `json:"required_confirmations"`

	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`

	TestMode    bool      `json:"test_mode"`
	ExplorerURL string    `json:"explorer_url,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`

	// User is set only on the admin queue (GET /admin/finance/crypto/deposits),
	// where support needs to know whose deposit it is. The per-user history
	// never populates it, so the field is absent there.
	User *CryptoDepositUserSummary `json:"user,omitempty"`
}

// CryptoDepositUserSummary identifies the account behind a deposit for the
// admin queue. Deliberately minimal: id + how to address them. No PII beyond
// name/email — same shape as InvestmentUserSummary.
type CryptoDepositUserSummary struct {
	ID       uuid.UUID `json:"id"`
	FullName string    `json:"full_name"`
	Email    string    `json:"email"`
}

// CryptoDepositListResponse is the paginated envelope for both the user's
// deposit history and the admin queue.
type CryptoDepositListResponse struct {
	Deposits []CryptoDepositResponse `json:"deposits"`
	Total    int64                   `json:"total"`
	Page     int                     `json:"page"`
	PageSize int                     `json:"page_size"`
}
