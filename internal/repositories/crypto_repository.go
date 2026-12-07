package repositories

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/mannykings2/propvest-backend/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CryptoRepository persists the crypto deposit tables (migration 000040).
//
// Every write that must be idempotent says so explicitly: CreateDeposit reports
// whether it inserted, and SaveCursor is an upsert. The watcher relies on both
// — a rescan may run any number of times without changing the books.
type CryptoRepository interface {
	// Addresses
	FindAddress(ctx context.Context, userID uuid.UUID, network string) (*models.CryptoDepositAddress, error)
	CreateAddress(ctx context.Context, address *models.CryptoDepositAddress) error
	ListAddresses(ctx context.Context, network string) ([]models.CryptoDepositAddress, error)

	// Deposits
	// CreateDeposit inserts a candidate deposit and reports whether it was new.
	// A duplicate (same network, tx_hash, log_index) inserts nothing and
	// returns false.
	CreateDeposit(ctx context.Context, deposit *models.CryptoDeposit) (bool, error)
	ListPendingDeposits(ctx context.Context, network string, limit int) ([]models.CryptoDeposit, error)
	ListDepositsByUser(ctx context.Context, userID uuid.UUID, limit, offset int) ([]models.CryptoDeposit, int64, error)
	// ListDeposits returns deposits across all users, optionally filtered by
	// status (empty = all), for the admin queue.
	ListDeposits(ctx context.Context, status string, limit, offset int) ([]models.CryptoDeposit, int64, error)

	// Cursor
	GetCursor(ctx context.Context, network string) (*models.CryptoScanCursor, error)
	SaveCursor(ctx context.Context, network string, lastBlock int64) error
	// RewindCursor moves the cursor back by blocks so the next scan re-reads
	// recent history. Inserting the same chain events again is a no-op, so a
	// rewind is always safe.
	RewindCursor(ctx context.Context, network string, blocks int64) error
}

type cryptoRepository struct {
	*BaseRepository
}

// NewCryptoRepository constructs the repository.
func NewCryptoRepository(db *gorm.DB) CryptoRepository {
	return &cryptoRepository{BaseRepository: NewBaseRepository(db)}
}

func (r *cryptoRepository) FindAddress(ctx context.Context, userID uuid.UUID, network string) (*models.CryptoDepositAddress, error) {
	var address models.CryptoDepositAddress
	err := r.WithContext(ctx).
		Where("user_id = ? AND network = ?", userID, network).
		First(&address).Error
	if err != nil {
		return nil, err
	}
	return &address, nil
}

func (r *cryptoRepository) CreateAddress(ctx context.Context, address *models.CryptoDepositAddress) error {
	// DoNothing on conflict: two concurrent "show me my address" requests must
	// not race into a unique-violation error. The caller re-reads after insert.
	return r.WithContext(ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(address).Error
}

func (r *cryptoRepository) ListAddresses(ctx context.Context, network string) ([]models.CryptoDepositAddress, error) {
	var addresses []models.CryptoDepositAddress
	err := r.WithContext(ctx).
		Where("network = ?", network).
		Order("created_at ASC").
		Find(&addresses).Error
	if err != nil {
		return nil, err
	}
	return addresses, nil
}

func (r *cryptoRepository) CreateDeposit(ctx context.Context, deposit *models.CryptoDeposit) (bool, error) {
	result := r.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "network"}, {Name: "tx_hash"}, {Name: "log_index"}},
			DoNothing: true,
		}).
		Create(deposit)
	if result.Error != nil {
		return false, result.Error
	}
	return result.RowsAffected > 0, nil
}

func (r *cryptoRepository) ListPendingDeposits(ctx context.Context, network string, limit int) ([]models.CryptoDeposit, error) {
	var deposits []models.CryptoDeposit
	err := r.WithContext(ctx).
		Where("network = ? AND status IN ?", network, []string{models.CryptoDepositPending, models.CryptoDepositConfirmed}).
		Order("block_number ASC, log_index ASC").
		Limit(limit).
		Find(&deposits).Error
	if err != nil {
		return nil, err
	}
	return deposits, nil
}

func (r *cryptoRepository) ListDepositsByUser(ctx context.Context, userID uuid.UUID, limit, offset int) ([]models.CryptoDeposit, int64, error) {
	query := r.WithContext(ctx).Model(&models.CryptoDeposit{}).Where("user_id = ?", userID)

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var deposits []models.CryptoDeposit
	// Count above and Find here share one statement; Session starts a fresh one
	// so the count's SELECT/aggregate cannot leak into the row query.
	if err := query.Session(&gorm.Session{}).
		Order("created_at DESC").
		Limit(limit).
		Offset(offset).
		Find(&deposits).Error; err != nil {
		return nil, 0, err
	}
	return deposits, total, nil
}

func (r *cryptoRepository) ListDeposits(ctx context.Context, status string, limit, offset int) ([]models.CryptoDeposit, int64, error) {
	query := r.WithContext(ctx).Model(&models.CryptoDeposit{})
	if status != "" {
		query = query.Where("status = ?", status)
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var deposits []models.CryptoDeposit
	// Preload("User") only on the admin queue query — the per-user list above
	// never loads identity, so nothing extra is exposed to the user endpoint.
	// Session again: Count ran on the same statement before this Find.
	if err := query.Session(&gorm.Session{}).
		Preload("User").
		Order("created_at DESC").
		Limit(limit).
		Offset(offset).
		Find(&deposits).Error; err != nil {
		return nil, 0, err
	}
	return deposits, total, nil
}

func (r *cryptoRepository) GetCursor(ctx context.Context, network string) (*models.CryptoScanCursor, error) {
	var cursor models.CryptoScanCursor
	err := r.WithContext(ctx).Where("network = ?", network).First(&cursor).Error
	if err != nil {
		return nil, err
	}
	return &cursor, nil
}

func (r *cryptoRepository) SaveCursor(ctx context.Context, network string, lastBlock int64) error {
	cursor := &models.CryptoScanCursor{
		Network:   network,
		LastBlock: lastBlock,
		UpdatedAt: time.Now().UTC(),
	}
	return r.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "network"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"last_block", "updated_at",
			}),
		}).
		Create(cursor).Error
}

func (r *cryptoRepository) RewindCursor(ctx context.Context, network string, blocks int64) error {
	if blocks <= 0 {
		return nil
	}
	return r.WithContext(ctx).
		Model(&models.CryptoScanCursor{}).
		Where("network = ?", network).
		UpdateColumn("last_block", gorm.Expr("GREATEST(last_block - ?, 0)", blocks)).Error
}
