package repositories

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/mannykings2/propvest-backend/internal/models"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type WalletRepository interface {
	Create(ctx context.Context, wallet *models.Wallet) error
	FindByID(ctx context.Context, id uuid.UUID) (*models.Wallet, error)
	FindByUserID(ctx context.Context, userID uuid.UUID) (*models.Wallet, error)
	Update(ctx context.Context, db *gorm.DB, wallet *models.Wallet) error
	UpdateBalance(ctx context.Context, db *gorm.DB, walletID uuid.UUID, mainBalance, earningsBalance int64) error
	CreateTransaction(ctx context.Context, db *gorm.DB, record *models.WalletTransaction) error
	GetTransactions(ctx context.Context, walletID uuid.UUID, limit, offset int) ([]models.WalletTransaction, error)
	GetTransactionByReference(ctx context.Context, reference string) (*models.WalletTransaction, error)
	FindByUserIDForUpdate(ctx context.Context, userID uuid.UUID, tx *gorm.DB) (*models.Wallet, error)
	TransactionExists(ctx context.Context, db *gorm.DB, reference string) (bool, error)
	ListTransactions(ctx context.Context, userID uuid.UUID, txType, status string, limit, offset int) ([]models.WalletTransaction, int64, error)
	LockFunds(ctx context.Context, userID uuid.UUID, amount int64, tx *gorm.DB) error
	ReleaseFundsOnSuccess(ctx context.Context, userID uuid.UUID, amount int64, tx *gorm.DB) error
	ReleaseFundsOnFailure(ctx context.Context, userID uuid.UUID, amount int64, tx *gorm.DB) error
	UpdateTransactionStatus(ctx context.Context, transactionID uuid.UUID, status string) error
	GetTransactionByID(ctx context.Context, transactionID uuid.UUID) (*models.WalletTransaction, error)
	GetPendingWithdrawalByUser(ctx context.Context, userID uuid.UUID) (*models.WalletTransaction, error)
}

type walletRepository struct {
	*BaseRepository
}

func NewWalletRepository(db *gorm.DB) WalletRepository {
	return &walletRepository{
		BaseRepository: NewBaseRepository(db),
	}
}

func (r *walletRepository) Create(ctx context.Context, wallet *models.Wallet) error {
	return r.WithContext(ctx).Create(wallet).Error
}

func (r *walletRepository) FindByID(ctx context.Context, id uuid.UUID) (*models.Wallet, error) {
	var wallet models.Wallet
	err := r.WithContext(ctx).Where("id = ?", id).First(&wallet).Error
	if err != nil {
		return nil, err
	}
	return &wallet, nil
}

func (r *walletRepository) FindByUserID(ctx context.Context, userID uuid.UUID) (*models.Wallet, error) {
	var wallet models.Wallet
	err := r.WithContext(ctx).Where("user_id = ?", userID).First(&wallet).Error
	if err != nil {
		return nil, err
	}
	return &wallet, nil
}

func (r *walletRepository) Update(ctx context.Context, db *gorm.DB, wallet *models.Wallet) error {
	if db == nil {
		db = r.db
	}
	return db.WithContext(ctx).Save(wallet).Error
}

func (r *walletRepository) UpdateBalance(ctx context.Context, db *gorm.DB, walletID uuid.UUID, mainBalance, earningsBalance int64) error {
	if db == nil {
		db = r.db
	}
	result := db.WithContext(ctx).Model(&models.Wallet{}).
		Where("id = ?", walletID).
		Updates(map[string]interface{}{
			"main_balance":     mainBalance,
			"earnings_balance": earningsBalance,
		})

	if result.Error != nil {
		return result.Error
	}

	if result.RowsAffected == 0 {
		return fmt.Errorf("wallet not found: %s", walletID)
	}

	return nil
}

func (r *walletRepository) FindByUserIDForUpdate(ctx context.Context, userID uuid.UUID, tx *gorm.DB) (*models.Wallet, error) {
	var wallet models.Wallet
	err := tx.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ?", userID).
		First(&wallet).Error
	if err != nil {
		return nil, err
	}
	return &wallet, nil
}

func (r *walletRepository) CreateTransaction(ctx context.Context, db *gorm.DB, record *models.WalletTransaction) error {
	if db == nil {
		db = r.db
	}
	return db.WithContext(ctx).Create(record).Error
}

func (r *walletRepository) GetTransactions(ctx context.Context, walletID uuid.UUID, limit, offset int) ([]models.WalletTransaction, error) {
	var transactions []models.WalletTransaction
	err := r.WithContext(ctx).
		Where("wallet_id = ?", walletID).
		Order("created_at DESC").
		Limit(limit).
		Offset(offset).
		Find(&transactions).Error
	if err != nil {
		return nil, err
	}
	return transactions, nil
}

func (r *walletRepository) GetTransactionByReference(ctx context.Context, reference string) (*models.WalletTransaction, error) {
	var transaction models.WalletTransaction
	err := r.WithContext(ctx).Where("reference = ?", reference).First(&transaction).Error
	if err != nil {
		return nil, err
	}
	return &transaction, nil
}

func (r *walletRepository) TransactionExists(ctx context.Context, db *gorm.DB, reference string) (bool, error) {
	if db == nil {
		db = r.db
	}
	var count int64
	err := db.WithContext(ctx).Model(&models.WalletTransaction{}).Where("reference = ?", reference).Count(&count).Error
	if err != nil {
		return false, err
	}
	return count > 0, nil
}

func (r *walletRepository) ListTransactions(ctx context.Context, userID uuid.UUID, txType, status string, limit, offset int) ([]models.WalletTransaction, int64, error) {
	q := r.WithContext(ctx).Model(&models.WalletTransaction{}).Where("user_id = ?", userID)
	if txType != "" {
		q = q.Where("type = ?", txType)
	}
	if status != "" {
		q = q.Where("status = ?", status)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	var txns []models.WalletTransaction
	if err := q.Order("created_at DESC").Limit(limit).Offset(offset).Find(&txns).Error; err != nil {
		return nil, 0, err
	}
	return txns, total, nil
}

func (r *walletRepository) LockFunds(ctx context.Context, userID uuid.UUID, amount int64, tx *gorm.DB) error {
	var wallet models.Wallet
	if err := tx.WithContext(ctx).
		Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("user_id = ?", userID).
		First(&wallet).Error; err != nil {
		return fmt.Errorf("failed to lock wallet: %w", err)
	}

	availableBalance := wallet.MainBalance - wallet.LockedBalance
	if availableBalance < amount {
		return fmt.Errorf("insufficient available balance: have %d, need %d", availableBalance, amount)
	}

	result := tx.WithContext(ctx).Model(&models.Wallet{}).
		Where("user_id = ?", userID).
		Update("locked_balance", gorm.Expr("locked_balance + ?", amount))

	if result.Error != nil {
		return fmt.Errorf("failed to lock funds: %w", result.Error)
	}

	if result.RowsAffected == 0 {
		return fmt.Errorf("wallet not found for user: %s", userID)
	}

	return nil
}

func (r *walletRepository) ReleaseFundsOnSuccess(ctx context.Context, userID uuid.UUID, amount int64, tx *gorm.DB) error {
	result := tx.WithContext(ctx).Model(&models.Wallet{}).
		Where("user_id = ?", userID).
		Updates(map[string]interface{}{
			"main_balance":   gorm.Expr("main_balance - ?", amount),
			"locked_balance": gorm.Expr("locked_balance - ?", amount),
		})

	if result.Error != nil {
		return fmt.Errorf("failed to release funds on success: %w", result.Error)
	}

	if result.RowsAffected == 0 {
		return fmt.Errorf("wallet not found for user: %s", userID)
	}

	return nil
}

func (r *walletRepository) ReleaseFundsOnFailure(ctx context.Context, userID uuid.UUID, amount int64, tx *gorm.DB) error {
	result := tx.WithContext(ctx).Model(&models.Wallet{}).
		Where("user_id = ?", userID).
		Update("locked_balance", gorm.Expr("locked_balance - ?", amount))

	if result.Error != nil {
		return fmt.Errorf("failed to release funds on failure: %w", result.Error)
	}

	if result.RowsAffected == 0 {
		return fmt.Errorf("wallet not found for user: %s", userID)
	}

	return nil
}

func (r *walletRepository) UpdateTransactionStatus(ctx context.Context, transactionID uuid.UUID, status string) error {
	result := r.WithContext(ctx).Model(&models.WalletTransaction{}).
		Where("id = ?", transactionID).
		Update("status", status)

	if result.Error != nil {
		return fmt.Errorf("failed to update transaction status: %w", result.Error)
	}

	if result.RowsAffected == 0 {
		return fmt.Errorf("transaction not found: %s", transactionID)
	}

	return nil
}

func (r *walletRepository) GetTransactionByID(ctx context.Context, transactionID uuid.UUID) (*models.WalletTransaction, error) {
	var transaction models.WalletTransaction
	err := r.WithContext(ctx).Where("id = ?", transactionID).First(&transaction).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, fmt.Errorf("transaction not found: %s", transactionID)
		}
		return nil, fmt.Errorf("failed to get transaction: %w", err)
	}
	return &transaction, nil
}

// GetPendingWithdrawalByUser checks if user has a pending withdrawal.
// Users can only have one pending withdrawal at a time to prevent race conditions.
func (r *walletRepository) GetPendingWithdrawalByUser(ctx context.Context, userID uuid.UUID) (*models.WalletTransaction, error) {
	var transaction models.WalletTransaction
	err := r.WithContext(ctx).
		Where("user_id = ? AND type = ? AND status = ?", userID, "withdrawal", "pending").
		Order("created_at DESC").
		First(&transaction).Error

	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to check pending withdrawal: %w", err)
	}

	return &transaction, nil
}
