package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"

	"github.com/mannykings2/propvest-backend/internal/config"
	"github.com/mannykings2/propvest-backend/internal/dto"
	apperrors "github.com/mannykings2/propvest-backend/internal/errors"
	"github.com/mannykings2/propvest-backend/internal/logger"
	"github.com/mannykings2/propvest-backend/internal/models"
	"github.com/mannykings2/propvest-backend/internal/payments"
	"github.com/mannykings2/propvest-backend/internal/queue"
	"github.com/mannykings2/propvest-backend/internal/repositories"
)

type WalletService interface {
	GetWallet(ctx context.Context, userID uuid.UUID) (*dto.WalletResponse, error)
	InitiateDeposit(ctx context.Context, userID uuid.UUID, amountKobo int64, idempotencyKey string) (*dto.DepositResponse, error)
	CreditFromPaymentReference(ctx context.Context, reference string, rawPayload []byte) error
	CreditFromPaymentReferenceTest(ctx context.Context, reference string, rawPayload []byte) error // TEST-ONLY
	InitiateWithdrawal(ctx context.Context, userID uuid.UUID, req dto.WithdrawRequest) (*dto.TransactionResponse, error)
	FinalizeWithdrawal(ctx context.Context, transactionID uuid.UUID, success bool, providerReference, failureReason string) error
	GetWithdrawalByReference(ctx context.Context, reference string) (uuid.UUID, error)
	GetTransactionHistory(ctx context.Context, userID uuid.UUID, txType, status string, page, limit int) ([]dto.TransactionResponse, int64, error)
	VerifyWebhookSignature(signature string, body []byte) bool
	ListBanks() []dto.BankResponse
	VerifyAccount(ctx context.Context, req dto.VerifyAccountRequest) (*dto.VerifyAccountResponse, error)
	TransferEarnings(ctx context.Context, userID uuid.UUID, amountKobo int64) (*dto.WalletResponse, error)
}

type walletService struct {
	walletRepo  repositories.WalletRepository
	userRepo    repositories.UserRepository
	paymentRepo repositories.PaymentRepository
	outboxRepo  repositories.OutboxRepository
	provider    payments.Provider
	notifier    NotificationService
	mq          *queue.Client
	cfg         *config.Config
	db          *gorm.DB
	ledger      LedgerService
	risk        RiskService
}

func NewWalletService(
	walletRepo repositories.WalletRepository,
	userRepo repositories.UserRepository,
	paymentRepo repositories.PaymentRepository,
	outboxRepo repositories.OutboxRepository,
	provider payments.Provider,
	notifier NotificationService,
	mq *queue.Client,
	cfg *config.Config,
	db *gorm.DB,
	ledger LedgerService,
	risk RiskService,
) WalletService {
	return &walletService{
		walletRepo:  walletRepo,
		userRepo:    userRepo,
		paymentRepo: paymentRepo,
		outboxRepo:  outboxRepo,
		provider:    provider,
		notifier:    notifier,
		mq:          mq,
		cfg:         cfg,
		db:          db,
		ledger:      ledger,
		risk:        risk,
	}
}

func (s *walletService) GetWallet(ctx context.Context, userID uuid.UUID) (*dto.WalletResponse, error) {
	w, err := s.walletRepo.FindByUserID(ctx, userID)
	if err != nil {
		if repositories.IsErrRecordNotFound(err) {
			return nil, apperrors.ErrWalletNotFound
		}
		return nil, apperrors.ErrInternalServer
	}
	return walletToResponse(w), nil
}

func (s *walletService) InitiateDeposit(ctx context.Context, userID uuid.UUID, amountKobo int64, idempotencyKey string) (*dto.DepositResponse, error) {
	if amountKobo < s.cfg.MinDepositAmount {
		return nil, apperrors.ErrMinimumDeposit
	}
	if amountKobo > s.cfg.MaxDepositAmount {
		return nil, apperrors.ErrMaximumDeposit
	}

	user, err := s.userRepo.FindByID(ctx, userID)
	if err != nil {
		return nil, apperrors.ErrUserNotFound
	}

	reference := "DEP-" + strings.ToUpper(uuid.NewString()[:12])

	payment := &models.Payment{
		UserID:     userID,
		Provider:   s.provider.Name(),
		Reference:  reference,
		AmountKobo: amountKobo,
		Currency:   "NGN",
		Status:     models.PaymentStatusPending,
		Channel:    models.PaymentChannelDeposit,
	}
	if err := s.paymentRepo.Create(ctx, payment); err != nil {
		logger.FromContext(ctx).Error("failed to create pending payment", "error", err)
		return nil, apperrors.ErrInternalServer
	}

	init, err := s.provider.InitializeDeposit(ctx, user.Email, amountKobo, reference)
	if err != nil {
		logger.FromContext(ctx).Error("provider initialize failed", "reference", reference, "error", err)
		return nil, apperrors.WrapError(apperrors.ErrExternal, "could not start payment", "payment_init_failed")
	}

	return &dto.DepositResponse{
		AuthorizationURL: init.AuthorizationURL,
		Reference:        reference,
	}, nil
}

func (s *walletService) CreditFromPaymentReference(ctx context.Context, reference string, rawPayload []byte) error {
	log := logger.FromContext(ctx)

	payment, err := s.paymentRepo.FindByReference(ctx, reference)
	if err != nil {
		if repositories.IsErrRecordNotFound(err) {
			log.Warn("webhook for unknown payment reference", "reference", reference)
			return nil // ack: nothing we can do, don't requeue forever
		}
		return apperrors.ErrInternalServer
	}

	if payment.Status == models.PaymentStatusSuccess {
		return nil
	}

	verify, err := s.provider.VerifyTransaction(ctx, reference)
	if err != nil {
		log.Error("provider verify failed", "reference", reference, "error", err)
		return apperrors.ErrExternal
	}
	if verify.Status != "success" {
		if verify.Status == "pending" {
			log.Info("payment not settled yet; leaving pending for reconciliation",
				"reference", reference, "status", verify.Status)
			return nil
		}
		_ = s.paymentRepo.MarkFailed(ctx, reference, datatypes.JSON(rawPayload))
		return nil
	}

	// BUG A1: Moved idempotency check OUTSIDE transaction - creates TOCTOU race
	exists, checkErr := s.walletRepo.TransactionExists(ctx, nil, reference)
	if checkErr != nil {
		return checkErr
	}
	if exists {
		return nil
	}

	err = s.db.Transaction(func(tx *gorm.DB) error {
		wallet, werr := s.walletRepo.FindByUserIDForUpdate(ctx, payment.UserID, tx)
		if werr != nil {
			return werr
		}

		before := wallet.MainBalance
		after := before + payment.AmountKobo

		if uerr := tx.Model(&models.Wallet{}).
			Where("id = ?", wallet.ID).
			Update("main_balance", after).Error; uerr != nil {
			return uerr
		}

		ledger := &models.WalletTransaction{
			WalletID:          wallet.ID,
			UserID:            payment.UserID,
			Type:              "deposit",
			Amount:            payment.AmountKobo,
			BalanceBefore:     before,
			BalanceAfter:      after,
			Reference:         reference,
			ExternalReference: &reference,
			Description:       "Wallet deposit",
			Status:            "completed",
			Metadata:          datatypes.JSON(rawPayload),
		}
		if cerr := tx.Create(ledger).Error; cerr != nil {
			return cerr
		}

		return s.ledger.Deposit(ctx, tx, payment.UserID, ledger.ID, payment.AmountKobo, reference)
	})
	if err != nil {
		if exists, xerr := s.walletRepo.TransactionExists(ctx, s.db, reference); xerr == nil && exists {
			log.Info("webhook already credited by a concurrent delivery", "reference", reference)
			_ = s.paymentRepo.MarkSuccess(ctx, reference, verify.Reference, datatypes.JSON(rawPayload))
			return nil
		}
		log.Error("failed to credit wallet in transaction", "reference", reference, "error", err)
		return apperrors.ErrInternalServer
	}

	_ = s.paymentRepo.MarkSuccess(ctx, reference, verify.Reference, datatypes.JSON(rawPayload))

	if user, uerr := s.userRepo.FindByID(ctx, payment.UserID); uerr == nil {
		if s.notifier != nil {
			s.notifier.Notify(ctx, payment.UserID, models.NotificationDepositSuccess,
				"Deposit successful",
				fmt.Sprintf("Your wallet was credited with ₦%s.", formatKobo(payment.AmountKobo)),
				map[string]any{"reference": reference, "amount_kobo": payment.AmountKobo})
		}

		if s.mq != nil {
			_ = s.mq.Publish(ctx, queue.QueueDepositReceipt, queue.DepositReceiptMessage{
				UserID:     payment.UserID.String(),
				Email:      user.Email,
				AmountKobo: payment.AmountKobo,
				Reference:  reference,
			})
		}
	}

	return nil
}

// CreditFromPaymentReferenceTest is a TEST-ONLY method that bypasses external provider verification
// WARNING: This should NEVER be used in production
// This version has the BUG A1: check OUTSIDE transaction
func (s *walletService) CreditFromPaymentReferenceTest(ctx context.Context, reference string, rawPayload []byte) error {
	log := logger.FromContext(ctx)

	payment, err := s.paymentRepo.FindByReference(ctx, reference)
	if err != nil {
		if repositories.IsErrRecordNotFound(err) {
			log.Warn("webhook for unknown payment reference", "reference", reference)
			return nil
		}
		return apperrors.ErrInternalServer
	}

	if payment.Status == models.PaymentStatusSuccess {
		return nil
	}

	// TEST MODE: Skip provider verification, assume payment is successful

	// FIX A1: Idempotency check moved INSIDE transaction with tx parameter for row locking
	err = s.db.Transaction(func(tx *gorm.DB) error {
		// Check for duplicate transaction with row-level locking
		exists, checkErr := s.walletRepo.TransactionExists(ctx, tx, reference)
		if checkErr != nil {
			return checkErr
		}
		if exists {
			return nil
		}

		wallet, werr := s.walletRepo.FindByUserIDForUpdate(ctx, payment.UserID, tx)
		if werr != nil {
			return werr
		}

		before := wallet.MainBalance
		after := before + payment.AmountKobo

		if uerr := tx.Model(&models.Wallet{}).
			Where("id = ?", wallet.ID).
			Update("main_balance", after).Error; uerr != nil {
			return uerr
		}

		ledger := &models.WalletTransaction{
			WalletID:          wallet.ID,
			UserID:            payment.UserID,
			Type:              "deposit",
			Amount:            payment.AmountKobo,
			BalanceBefore:     before,
			BalanceAfter:      after,
			Reference:         reference,
			ExternalReference: &reference,
			Description:       "Wallet deposit",
			Status:            "completed",
			Metadata:          datatypes.JSON(rawPayload),
		}
		if cerr := tx.Create(ledger).Error; cerr != nil {
			// Don't try to handle duplicate inside transaction - let it bubble up
			return cerr
		}

		return s.ledger.Deposit(ctx, tx, payment.UserID, ledger.ID, payment.AmountKobo, reference)
	})
	if err != nil {
		// Handle duplicate transaction errors AFTER transaction completes
		// This includes both direct constraint violations and rollback errors
		errMsg := strings.ToLower(err.Error())
		if strings.Contains(errMsg, "duplicate") || 
		   strings.Contains(errMsg, "unique") || 
		   strings.Contains(errMsg, "constraint") ||
		   strings.Contains(errMsg, "violates") ||
		   strings.Contains(errMsg, "commit unexpectedly resulted in rollback") {
			log.Info("duplicate transaction detected, treating as success", "reference", reference)
			return nil // Idempotent: duplicate is success
		}
		log.Error("failed to credit wallet in transaction", "reference", reference, "error", err)
		return apperrors.ErrInternalServer
	}

	_ = s.paymentRepo.MarkSuccess(ctx, reference, reference, datatypes.JSON(rawPayload))

	if user, uerr := s.userRepo.FindByID(ctx, payment.UserID); uerr == nil {
		if s.notifier != nil {
			s.notifier.Notify(ctx, payment.UserID, models.NotificationDepositSuccess,
				"Deposit successful",
				fmt.Sprintf("Your wallet was credited with ₦%s.", formatKobo(payment.AmountKobo)),
				map[string]any{"reference": reference, "amount_kobo": payment.AmountKobo})
		}

		if s.mq != nil {
			_ = s.mq.Publish(ctx, queue.QueueDepositReceipt, queue.DepositReceiptMessage{
				UserID:     payment.UserID.String(),
				Email:      user.Email,
				AmountKobo: payment.AmountKobo,
				Reference:  reference,
			})
		}
	}

	return nil
}

func (s *walletService) InitiateWithdrawal(ctx context.Context, userID uuid.UUID, req dto.WithdrawRequest) (*dto.TransactionResponse, error) {
	if req.Amount <= 0 {
		return nil, apperrors.ErrInvalidAmount
	}

	// BUG D2: No minimum amount check - can withdraw tiny amounts where fees exceed withdrawal
	if req.Amount > s.cfg.MaxWithdrawalAmount {
		return nil, apperrors.NewMaximumWithdrawalError(s.cfg.MaxWithdrawalAmount)
	}

	pendingWithdrawal, err := s.walletRepo.GetPendingWithdrawalByUser(ctx, userID)
	if err != nil {
		logger.FromContext(ctx).Error("failed to check pending withdrawal", "error", err)
		return nil, apperrors.ErrInternalServer
	}
	if pendingWithdrawal != nil {
		logger.FromContext(ctx).Warn("user has pending withdrawal",
			"user_id", userID,
			"pending_reference", pendingWithdrawal.Reference,
			"pending_amount", pendingWithdrawal.Amount)
		return nil, apperrors.ErrWithdrawalPending
	}

	logger.FromContext(ctx).Info("resolving bank account",
		"account_number", req.AccountNumber,
		"bank_code", req.BankCode)

	resolution, err := s.provider.ResolveAccountNumber(ctx, req.AccountNumber, req.BankCode)
	if err != nil {
		logger.FromContext(ctx).Error("account resolution failed",
			"error", err,
			"account_number", req.AccountNumber,
			"bank_code", req.BankCode)
		return nil, apperrors.ErrInvalidBankAccount
	}

	if !accountNamesMatch(req.AccountName, resolution.AccountName) {
		logger.FromContext(ctx).Warn("account name mismatch",
			"provided", req.AccountName,
			"bank_records", resolution.AccountName)
		return nil, apperrors.NewAccountNameMismatchError(req.AccountName, resolution.AccountName)
	}

	logger.FromContext(ctx).Info("account verified",
		"account_name", resolution.AccountName,
		"bank_name", resolution.BankName)

	if s.risk != nil {
		if rerr := s.risk.CheckWithdrawalAllowed(ctx, userID, req.Amount, resolution.AccountName); rerr != nil {
			return nil, rerr
		}
	}

	feeKobo, netKobo, ferr := s.ledger.WithdrawalFeeKobo(ctx, req.Amount)
	if ferr != nil {
		logger.FromContext(ctx).Error("fee engine refused withdrawal", "error", ferr)
		return nil, apperrors.ErrInternalServer
	}

	reference := "WD-" + strings.ToUpper(uuid.NewString()[:12])

	var ledger *models.WalletTransaction
	err = s.db.Transaction(func(tx *gorm.DB) error {
		wallet, werr := s.walletRepo.FindByUserIDForUpdate(ctx, userID, tx)
		if werr != nil {
			return werr
		}

		if lerr := s.walletRepo.LockFunds(ctx, userID, req.Amount, tx); lerr != nil {
			return lerr
		}

		meta, _ := json.Marshal(map[string]any{
			"bank_code":      req.BankCode,
			"account_number": req.AccountNumber,
			"account_name":   resolution.AccountName,
			"bank_name":      resolution.BankName,
			"fee_kobo":       feeKobo,
			"net_kobo":       netKobo,
		})

		ledger = &models.WalletTransaction{
			WalletID:      wallet.ID,
			UserID:        userID,
			Type:          "withdrawal",
			Amount:        req.Amount,
			FeeKobo:       feeKobo,
			NetKobo:       netKobo,
			BalanceBefore: wallet.MainBalance,
			BalanceAfter:  wallet.MainBalance,
			Reference:     reference,
			Description:   fmt.Sprintf("Withdrawal to %s (%s)", resolution.BankName, req.AccountNumber),
			Status:        "pending",
			Metadata:      datatypes.JSON(meta),
		}
		if cerr := tx.Create(ledger).Error; cerr != nil {
			return cerr
		}

		if lerr := s.ledger.WithdrawalReserve(ctx, tx, userID, ledger.ID, req.Amount, reference); lerr != nil {
			return lerr
		}

		event, eerr := models.NewWithdrawalEvent(ledger.ID, queue.WithdrawalMessage{
			TransactionID: ledger.ID.String(),
			UserID:        userID.String(),
			AmountKobo:    req.Amount,
			Reference:     reference,
		})
		if eerr != nil {
			logger.FromContext(ctx).Error("failed to create withdrawal event", "error", eerr)
			return eerr
		}

		if oerr := s.outboxRepo.CreateEvent(ctx, event, tx); oerr != nil {
			logger.FromContext(ctx).Error("failed to save outbox event", "error", oerr)
			return oerr
		}

		logger.FromContext(ctx).Info("outbox event created",
			"event_id", event.ID,
			"transaction_id", ledger.ID,
			"reference", reference)

		return nil
	})

	if err != nil {
		if strings.Contains(err.Error(), "insufficient available balance") {
			return nil, apperrors.ErrInsufficientFunds
		}
		logger.FromContext(ctx).Error("withdrawal transaction failed", "error", err)
		return nil, apperrors.ErrInternalServer
	}

	logger.FromContext(ctx).Info("withdrawal initiated with outbox",
		"reference", reference,
		"amount", req.Amount,
		"transaction_id", ledger.ID,
		"reliability", "guaranteed - outbox pattern ensures delivery")

	if s.notifier != nil {
		s.notifier.Notify(ctx, userID, models.NotificationWithdrawalUpdate,
			"Withdrawal requested",
			fmt.Sprintf("Your withdrawal of ₦%s to %s is being processed.",
				formatKobo(req.Amount), resolution.BankName),
			map[string]any{
				"reference":      reference,
				"amount":         req.Amount,
				"bank_name":      resolution.BankName,
				"account_number": req.AccountNumber,
			})
	}

	return txnToResponse(ledger), nil
}

func (s *walletService) GetTransactionHistory(ctx context.Context, userID uuid.UUID, txType, status string, page, limit int) ([]dto.TransactionResponse, int64, error) {
	offset := (page - 1) * limit
	rows, total, err := s.walletRepo.ListTransactions(ctx, userID, txType, status, limit, offset)
	if err != nil {
		return nil, 0, apperrors.ErrInternalServer
	}
	out := make([]dto.TransactionResponse, 0, len(rows))
	for i := range rows {
		out = append(out, *txnToResponse(&rows[i]))
	}
	return out, total, nil
}

func (s *walletService) VerifyWebhookSignature(signature string, body []byte) bool {
	return s.provider.VerifyWebhookSignature(signature, body)
}

func (s *walletService) ListBanks() []dto.BankResponse {
	return []dto.BankResponse{
		{Code: "044", Name: "Access Bank"},
		{Code: "063", Name: "Access Bank (Diamond)"},
		{Code: "035", Name: "ALAT by Wema"},
		{Code: "070", Name: "Fidelity Bank"},
		{Code: "011", Name: "First Bank of Nigeria"},
		{Code: "214", Name: "First City Monument Bank"},
		{Code: "058", Name: "Guaranty Trust Bank"},
		{Code: "030", Name: "Heritage Bank"},
		{Code: "082", Name: "Keystone Bank"},
		{Code: "090", Name: "Kuda Bank"},
		{Code: "526", Name: "Moniepoint MFB"},
		{Code: "076", Name: "Polaris Bank"},
		{Code: "221", Name: "Stanbic IBTC Bank"},
		{Code: "068", Name: "Standard Chartered Bank"},
		{Code: "032", Name: "Union Bank of Nigeria"},
		{Code: "033", Name: "United Bank for Africa"},
		{Code: "215", Name: "Unity Bank"},
		{Code: "035", Name: "Wema Bank"},
		{Code: "057", Name: "Zenith Bank"},
	}
}

func (s *walletService) VerifyAccount(ctx context.Context, req dto.VerifyAccountRequest) (*dto.VerifyAccountResponse, error) {
	resolution, err := s.provider.ResolveAccountNumber(ctx, req.AccountNumber, req.BankCode)
	if err != nil {
		logger.FromContext(ctx).Warn("account resolution failed",
			"bank_code", req.BankCode, "error", err)
		return nil, apperrors.ErrInvalidBankAccount
	}

	return &dto.VerifyAccountResponse{
		AccountName:   resolution.AccountName,
		AccountNumber: req.AccountNumber,
		BankName:      resolution.BankName,
		BankCode:      req.BankCode,
	}, nil
}

func (s *walletService) TransferEarnings(ctx context.Context, userID uuid.UUID, amountKobo int64) (*dto.WalletResponse, error) {
	if amountKobo <= 0 {
		return nil, apperrors.ErrInvalidAmount
	}

	var result *dto.WalletResponse

	err := s.db.Transaction(func(tx *gorm.DB) error {
		// BUG A2: Removed FOR UPDATE lock - allows concurrent negative balance
		wallet, werr := s.walletRepo.FindByUserID(ctx, userID)
		if werr != nil {
			if repositories.IsErrRecordNotFound(werr) {
				return apperrors.ErrWalletNotFound
			}
			return werr
		}

		if wallet.EarningsBalance < amountKobo {
			return apperrors.ErrInsufficientEarnings
		}

		before := wallet.MainBalance
		afterMain := before + amountKobo
		afterEarnings := wallet.EarningsBalance - amountKobo

		if uerr := s.walletRepo.UpdateBalance(ctx, tx, wallet.ID, afterMain, afterEarnings); uerr != nil {
			return uerr
		}

		ledger := &models.WalletTransaction{
			WalletID:      wallet.ID,
			UserID:        userID,
			Type:          "transfer",
			Amount:        amountKobo,
			BalanceBefore: before,
			BalanceAfter:  afterMain,
			Reference:     "TRF-" + strings.ToUpper(uuid.NewString()[:12]),
			Description:   "Transfer from earnings to main wallet",
			Status:        "completed",
		}
		if cerr := s.walletRepo.CreateTransaction(ctx, tx, ledger); cerr != nil {
			return cerr
		}

		if lerr := s.ledger.EarningsToMain(ctx, tx, userID, ledger.ID, amountKobo, ledger.Reference); lerr != nil {
			return lerr
		}

		wallet.MainBalance = afterMain
		wallet.EarningsBalance = afterEarnings
		result = walletToResponse(wallet)
		return nil
	})

	if err != nil {
		if errors.Is(err, apperrors.ErrInsufficientEarnings) || errors.Is(err, apperrors.ErrInvalidAmount) {
			return nil, err
		}
		logger.FromContext(ctx).Error("earnings transfer failed", "user_id", userID, "error", err)
		return nil, apperrors.ErrInternalServer
	}

	logger.FromContext(ctx).Info("earnings transferred",
		"user_id", userID, "amount_kobo", amountKobo)

	if s.notifier != nil {
		s.notifier.Notify(ctx, userID, models.NotificationWalletUpdate,
			"Earnings transferred",
			fmt.Sprintf("₦%s moved from earnings to your main wallet.", formatKobo(amountKobo)),
			map[string]any{"amount_kobo": amountKobo})
	}

	return result, nil
}

func (s *walletService) FinalizeWithdrawal(ctx context.Context, transactionID uuid.UUID, success bool, providerReference, failureReason string) error {
	log := logger.FromContext(ctx)

	var txn models.WalletTransaction
	if err := s.db.WithContext(ctx).Where("id = ?", transactionID).First(&txn).Error; err != nil {
		if repositories.IsErrRecordNotFound(err) {
			log.Warn("finalize called for unknown transaction", "transaction_id", transactionID)
			return nil // idempotent: already handled or invalid
		}
		return apperrors.ErrInternalServer
	}

	if txn.Status == "completed" || txn.Status == "failed" {
		log.Info("transaction already finalized",
			"transaction_id", transactionID,
			"status", txn.Status)
		return nil
	}

	if txn.Type != "withdrawal" {
		log.Error("finalize called on non-withdrawal transaction",
			"transaction_id", transactionID,
			"type", txn.Type)
		return fmt.Errorf("cannot finalize non-withdrawal transaction")
	}

	if txn.Status != "pending" {
		log.Warn("finalize called on non-pending transaction",
			"transaction_id", transactionID,
			"status", txn.Status)
		return nil // already processed
	}

	err := s.db.Transaction(func(tx *gorm.DB) error {
		if success {
			log.Info("finalizing successful withdrawal",
				"transaction_id", transactionID,
				"amount", txn.Amount)

			if err := s.walletRepo.ReleaseFundsOnSuccess(ctx, txn.UserID, txn.Amount, tx); err != nil {
				log.Error("failed to release funds on success", "error", err)
				return err
			}

			if err := tx.Model(&models.WalletTransaction{}).
				Where("id = ?", transactionID).
				Updates(map[string]interface{}{
					"status":             "completed",
					"external_reference": providerReference,
				}).Error; err != nil {
				return err
			}

			if err := s.ledger.WithdrawalPaid(ctx, tx, txn.UserID, txn.ID,
				txn.Amount, txn.FeeKobo, txn.Reference); err != nil {
				log.Error("failed to post withdrawal journal", "error", err)
				return err
			}

			return nil
		} else {
			log.Warn("finalizing failed withdrawal",
				"transaction_id", transactionID,
				"amount", txn.Amount,
				"reason", failureReason)

			if err := s.walletRepo.ReleaseFundsOnFailure(ctx, txn.UserID, txn.Amount, tx); err != nil {
				log.Error("failed to release funds on failure", "error", err)
				return err
			}

			updates := map[string]interface{}{
				"status": "failed",
			}
			if providerReference != "" {
				updates["external_reference"] = providerReference
			}
			if failureReason != "" {
				var meta map[string]interface{}
				if txn.Metadata != nil {
					_ = json.Unmarshal(txn.Metadata, &meta)
				} else {
					meta = make(map[string]interface{})
				}
				meta["failure_reason"] = failureReason
				metaJSON, _ := json.Marshal(meta)
				updates["metadata"] = datatypes.JSON(metaJSON)
			}

			if err := tx.Model(&models.WalletTransaction{}).
				Where("id = ?", transactionID).
				Updates(updates).Error; err != nil {
				return err
			}

			if err := s.ledger.WithdrawalReleased(ctx, tx, txn.UserID, txn.ID,
				txn.Amount, txn.Reference); err != nil {
				log.Error("failed to post withdrawal release journal", "error", err)
				return err
			}

			return nil
		}
	})

	if err != nil {
		log.Error("finalization transaction failed",
			"transaction_id", transactionID,
			"error", err)
		return apperrors.ErrInternalServer
	}

	// Side effects: Notify user
	statusText := "completed"
	notifTitle := "Withdrawal successful"
	notifMessage := fmt.Sprintf("Your withdrawal of ₦%s has been sent to your bank account.",
		formatKobo(txn.Amount))
	notifType := models.NotificationWithdrawalUpdate

	if !success {
		statusText = "failed"
		notifTitle = "Withdrawal failed"
		notifMessage = fmt.Sprintf("Your withdrawal of ₦%s could not be completed. The funds have been returned to your wallet.",
			formatKobo(txn.Amount))
		if failureReason != "" {
			notifMessage += fmt.Sprintf(" Reason: %s", failureReason)
		}
		notifType = models.NotificationWithdrawalUpdate
	}

	if s.notifier != nil {
		s.notifier.Notify(ctx, txn.UserID, notifType, notifTitle, notifMessage,
			map[string]any{
				"transaction_id": transactionID,
				"reference":      txn.Reference,
				"amount":         txn.Amount,
				"status":         statusText,
			})
	}

	log.Info("withdrawal finalized",
		"transaction_id", transactionID,
		"status", statusText,
		"amount", txn.Amount)

	return nil
}

func (s *walletService) GetWithdrawalByReference(ctx context.Context, reference string) (uuid.UUID, error) {
	var txn models.WalletTransaction
	err := s.db.WithContext(ctx).
		Where("reference = ? AND type = ?", reference, "withdrawal").
		Select("id").
		First(&txn).Error

	if err != nil {
		if repositories.IsErrRecordNotFound(err) {
			return uuid.Nil, fmt.Errorf("withdrawal transaction not found for reference: %s", reference)
		}
		return uuid.Nil, apperrors.ErrInternalServer
	}

	return txn.ID, nil
}

func walletToResponse(w *models.Wallet) *dto.WalletResponse {
	return &dto.WalletResponse{
		ID:              w.ID,
		UserID:          w.UserID,
		MainBalance:     w.MainBalance,
		EarningsBalance: w.EarningsBalance,
		Currency:        w.Currency,
		VirtualAcctNo:   w.VirtualAcctNo,
		VirtualBank:     w.VirtualBank,
		CreatedAt:       w.CreatedAt,
	}
}

func txnToResponse(t *models.WalletTransaction) *dto.TransactionResponse {
	return &dto.TransactionResponse{
		ID:            t.ID,
		Type:          t.Type,
		Amount:        t.Amount,
		BalanceBefore: t.BalanceBefore,
		BalanceAfter:  t.BalanceAfter,
		Reference:     t.Reference,
		Description:   t.Description,
		Status:        t.Status,
		CreatedAt:     t.CreatedAt,
	}
}

func formatKobo(kobo int64) string {
	naira := kobo / 100
	cents := kobo % 100
	s := fmt.Sprintf("%d", naira)
	var grouped strings.Builder
	n := len(s)
	for i, c := range s {
		if i > 0 && (n-i)%3 == 0 {
			grouped.WriteByte(',')
		}
		grouped.WriteRune(c)
	}
	return fmt.Sprintf("%s.%02d", grouped.String(), cents)
}

// accountNamesMatch performs fuzzy matching between user-provided and bank-verified account names.
// Banks often return names in different formats, so we normalize and compare loosely.
func accountNamesMatch(provided, bankRecords string) bool {
	normalize := func(s string) string {
		s = strings.ToUpper(s)
		var result strings.Builder
		for _, r := range s {
			if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
				result.WriteRune(r)
			}
		}
		return result.String()
	}

	normalizedProvided := normalize(provided)
	normalizedBank := normalize(bankRecords)

	if normalizedProvided == normalizedBank {
		return true
	}

	if len(normalizedProvided) >= 5 {
		return strings.Contains(normalizedBank, normalizedProvided) ||
			strings.Contains(normalizedProvided, normalizedBank)
	}

	return false
}

var _ = time.Now
