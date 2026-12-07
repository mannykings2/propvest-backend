package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
)

// Crypto deposit statuses (migration 000040).
const (
	CryptoDepositPending   = "pending"
	CryptoDepositConfirmed = "confirmed"
	CryptoDepositCredited  = "credited"
	CryptoDepositIgnored   = "ignored"
	CryptoDepositOrphaned  = "orphaned"
)

// CryptoDepositNetworkSepolia is the only network this build accepts. Anything
// else is refused at boot (see config.Validate) — test money must never be
// mistaken for real money.
const CryptoDepositNetworkSepolia = "sepolia"

// CryptoDepositAddress is a per-user, per-network receive-only address.
//
// No private key is stored (or derived) for it: receiving an ERC-20 needs only
// the public address. Test funds are worthless, so there is nothing to sweep and
// nothing that could be stolen.
type CryptoDepositAddress struct {
	ID      uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	UserID  uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:uq_crypto_address_user" json:"user_id"`
	Network string    `gorm:"size:20;not null;uniqueIndex:uq_crypto_address_user" json:"network"`
	Address string    `gorm:"size:42;not null" json:"address"`

	CreatedAt time.Time `json:"created_at"`
}

func (CryptoDepositAddress) TableName() string { return "crypto_deposit_addresses" }

// CryptoDeposit is one on-chain transfer observed by the watcher.
//
// The unique (network, tx_hash, log_index) key is the whole idempotency story:
// a rescan, a replayed webhook or a reorg re-delivery inserts nothing new, so a
// wallet can never be credited twice for the same chain event.
//
// AmountUnits is NUMERIC(78,0) because an ERC-20 uint256 can exceed int64. It
// is carried as a decimal string so no precision is lost between the database,
// big.Int maths and JSON.
type CryptoDeposit struct {
	ID       uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	UserID   uuid.UUID `gorm:"type:uuid;not null;index" json:"user_id"`
	Network  string    `gorm:"size:20;not null" json:"network"`
	Address  string    `gorm:"size:42;not null" json:"address"`
	Asset    string    `gorm:"size:10;not null" json:"asset"`
	Contract *string   `gorm:"size:42" json:"token_contract,omitempty"`

	TxHash      string `gorm:"column:tx_hash;size:66;not null" json:"tx_hash"`
	LogIndex    int    `gorm:"not null;default:0" json:"log_index"`
	BlockNumber int64  `gorm:"not null" json:"block_number"`

	AmountUnits   string `gorm:"type:numeric(78,0);not null" json:"amount_units"`
	UsdcAmount    string `gorm:"column:usdc_amount;type:numeric(38,6);not null" json:"usdc_amount"`
	KoboCredited  int64  `gorm:"not null;default:0" json:"kobo_credited"`
	Confirmations int    `gorm:"not null;default:0" json:"confirmations"`

	Status string  `gorm:"size:20;not null;default:'pending';index" json:"status"`
	Reason *string `gorm:"type:text" json:"reason,omitempty"`
	// PaymentID links to the payments row created when this deposit was
	// credited, so a crypto credit is reconcilable exactly like a card deposit.
	PaymentID *uuid.UUID `gorm:"type:uuid" json:"payment_id,omitempty"`

	TestMode bool           `gorm:"not null;default:true" json:"test_mode"`
	Raw      datatypes.JSON `gorm:"type:jsonb" json:"-"`

	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	// User is the association the admin queue loads with Preload("User") so a
	// deposit can be attributed to a person. User-facing queries never preload
	// it, so it stays zero there and no extra identity is exposed.
	User User `gorm:"foreignKey:UserID" json:"-"`
}

func (CryptoDeposit) TableName() string { return "crypto_deposits" }

// CryptoScanCursor records how far the watcher has read a chain. The scan only
// advances it after a block range has been fully persisted, so a crash simply
// re-reads the range next tick (and the unique key makes that free).
type CryptoScanCursor struct {
	Network   string    `gorm:"size:20;primaryKey" json:"network"`
	LastBlock int64     `gorm:"not null;default:0" json:"last_block"`
	UpdatedAt time.Time `json:"updated_at"`
}

func (CryptoScanCursor) TableName() string { return "crypto_scan_cursor" }
