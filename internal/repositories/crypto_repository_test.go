package repositories

import (
	"context"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"github.com/mannykings2/propvest-backend/internal/models"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// setupCryptoTestDB opens a pure-Go in-memory SQLite database and creates the
// two tables the crypto repository needs. DDL is hand-written because the real
// migration uses PostgreSQL-only pieces (gen_random_uuid(), jsonb) that SQLite
// does not have.
func setupCryptoTestDB(t *testing.T) *gorm.DB {
	t.Helper()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		DisableForeignKeyConstraintWhenMigrating: true,
	})
	require.NoError(t, err, "failed to open test database")

	require.NoError(t, db.Exec(`
		CREATE TABLE users (
			id TEXT PRIMARY KEY,
			user_code TEXT NOT NULL UNIQUE,
			email TEXT NOT NULL UNIQUE,
			phone TEXT NOT NULL UNIQUE,
			password_hash TEXT NOT NULL,
			full_name TEXT NOT NULL,
			kyc_status TEXT NOT NULL DEFAULT 'pending',
			role TEXT NOT NULL DEFAULT 'investor',
			is_active INTEGER NOT NULL DEFAULT 1,
			email_verified INTEGER NOT NULL DEFAULT 0,
			created_at DATETIME,
			updated_at DATETIME,
			deleted_at DATETIME
		)
	`).Error, "failed to create users table")

	require.NoError(t, db.Exec(`
		CREATE TABLE crypto_deposits (
			id TEXT PRIMARY KEY,
			user_id TEXT NOT NULL,
			network TEXT NOT NULL,
			address TEXT NOT NULL,
			asset TEXT NOT NULL,
			contract TEXT,
			tx_hash TEXT NOT NULL,
			log_index INTEGER NOT NULL DEFAULT 0,
			block_number INTEGER NOT NULL,
			amount_units TEXT NOT NULL,
			usdc_amount TEXT NOT NULL,
			kobo_credited INTEGER NOT NULL DEFAULT 0,
			confirmations INTEGER NOT NULL DEFAULT 0,
			status TEXT NOT NULL DEFAULT 'pending',
			reason TEXT,
			payment_id TEXT,
			test_mode INTEGER NOT NULL DEFAULT 1,
			raw TEXT,
			created_at DATETIME,
			updated_at DATETIME
		)
	`).Error, "failed to create crypto_deposits table")

	return db
}

func seedCryptoUser(t *testing.T, db *gorm.DB, id uuid.UUID, code, fullName, email string) {
	t.Helper()
	require.NoError(t, db.Exec(`
		INSERT INTO users (id, user_code, email, phone, password_hash, full_name)
		VALUES (?, ?, ?, ?, ?, ?)
	`, id.String(), code, email, "+2348000000000"+code, "hash", fullName).Error)
}

// seedCryptoDeposit inserts one deposit with an explicit created_at so ordering
// assertions are deterministic.
func seedCryptoDeposit(
	t *testing.T,
	db *gorm.DB,
	userID uuid.UUID,
	address, txHash string,
	logIndex int,
	status string,
	createdAt time.Time,
) {
	t.Helper()
	require.NoError(t, db.Exec(`
		INSERT INTO crypto_deposits (
			id, user_id, network, address, asset, contract, tx_hash, log_index,
			block_number, amount_units, usdc_amount, kobo_credited,
			confirmations, status, test_mode, created_at, updated_at
		) VALUES (?, ?, 'sepolia', ?, 'USDC', ?, ?, ?, 5123456, '20000000', '20',
		          2000, 3, ?, 1, ?, ?)
	`, uuid.New().String(), userID.String(), address, "0x1c7D4B196Cb0C7B01d743Fbc6116a902379C7238",
		txHash, logIndex, status, createdAt, createdAt).Error)
}

// TestListDepositsPreloadsUserOnlyForAdmin is the guard for the admin queue's
// "who does this deposit belong to" column: the admin query must load identity,
// the per-user query must not.
func TestListDepositsPreloadsUserOnlyForAdmin(t *testing.T) {
	db := setupCryptoTestDB(t)
	repo := NewCryptoRepository(db)
	ctx := context.Background()

	adaID := uuid.New()
	bolaID := uuid.New()
	seedCryptoUser(t, db, adaID, "USR-00001", "Ada Obi", "ada@example.com")
	seedCryptoUser(t, db, bolaID, "USR-00002", "Bola Ade", "bola@example.com")

	now := time.Now().UTC()
	seedCryptoDeposit(t, db, adaID, "0x9f2C000000000000000000000000000000004aE1", "0xaaa1", 0, models.CryptoDepositCredited, now.Add(-2*time.Minute))
	seedCryptoDeposit(t, db, bolaID, "0x9f2C000000000000000000000000000000004aE2", "0xbbb1", 0, models.CryptoDepositPending, now.Add(-1*time.Minute))

	// Admin queue: identity is loaded for every row.
	adminRows, adminTotal, err := repo.ListDeposits(ctx, "", 10, 0)
	require.NoError(t, err)
	require.Equal(t, int64(2), adminTotal)
	require.Len(t, adminRows, 2)

	byTx := map[string]models.CryptoDeposit{}
	for _, row := range adminRows {
		byTx[row.TxHash] = row
		require.NotEqual(t, uuid.Nil, row.User.ID, "admin row missing user id")
		assert.NotEmpty(t, row.User.FullName)
		assert.NotEmpty(t, row.User.Email)
	}
	assert.Equal(t, "Ada Obi", byTx["0xaaa1"].User.FullName)
	assert.Equal(t, "ada@example.com", byTx["0xaaa1"].User.Email)
	assert.Equal(t, "Bola Ade", byTx["0xbbb1"].User.FullName)

	// Per-user history: same rows, no identity attached.
	userRows, userTotal, err := repo.ListDepositsByUser(ctx, adaID, 10, 0)
	require.NoError(t, err)
	require.Equal(t, int64(1), userTotal)
	require.Len(t, userRows, 1)
	assert.Equal(t, uuid.Nil, userRows[0].User.ID, "user row must not carry a preloaded user")
	assert.Empty(t, userRows[0].User.Email)
}

// TestListDepositsCountAndFindShareStatement covers the Count + Find pair on one
// chain: the total must count the filtered set while the page applies limit and
// offset, and Status filtering must not leak into the row query.
func TestListDepositsCountAndFindShareStatement(t *testing.T) {
	db := setupCryptoTestDB(t)
	repo := NewCryptoRepository(db)
	ctx := context.Background()

	userID := uuid.New()
	seedCryptoUser(t, db, userID, "USR-00003", "Chidi Eze", "chidi@example.com")

	now := time.Now().UTC()
	seedCryptoDeposit(t, db, userID, "0x9f2C000000000000000000000000000000004aE1", "0xccc1", 0, models.CryptoDepositPending, now.Add(-3*time.Minute))
	seedCryptoDeposit(t, db, userID, "0x9f2C000000000000000000000000000000004aE1", "0xccc2", 1, models.CryptoDepositPending, now.Add(-2*time.Minute))
	seedCryptoDeposit(t, db, userID, "0x9f2C000000000000000000000000000000004aE1", "0xccc3", 2, models.CryptoDepositIgnored, now.Add(-1*time.Minute))

	// Filtered total counts only pending, newest first, one row per page.
	page1, total, err := repo.ListDeposits(ctx, models.CryptoDepositPending, 1, 0)
	require.NoError(t, err)
	assert.Equal(t, int64(2), total, "total must count the filtered set, not the page")
	require.Len(t, page1, 1)
	assert.Equal(t, "0xccc2", page1[0].TxHash, "newest pending row first")
	assert.Equal(t, models.CryptoDepositPending, page1[0].Status)

	page2, total, err := repo.ListDeposits(ctx, models.CryptoDepositPending, 1, 1)
	require.NoError(t, err)
	assert.Equal(t, int64(2), total)
	require.Len(t, page2, 1)
	assert.Equal(t, "0xccc1", page2[0].TxHash)

	// Unfiltered: all three, and the ignored row is visible.
	all, allTotal, err := repo.ListDeposits(ctx, "", 10, 0)
	require.NoError(t, err)
	assert.Equal(t, int64(3), allTotal)
	require.Len(t, all, 3)
	assert.Equal(t, "0xccc3", all[0].TxHash, "newest row first")
}
