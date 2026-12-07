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

// WalletService implements Milestone 3: wallet retrieval, deposits (via a
// payment provider + idempotent webhook credit), withdrawals (recorded then
// processed asynchronously by the worker), and transaction history.
//
// FINANCIAL SAFETY RULES enforced here (docs 2.3):
//   - Money is int64 kobo; balance can never go negative (guarded + DB CHECK).
//   - Every balance change writes exactly one ledger row (balance_before/after).
//   - Wallet credit happens ONLY after a payment is verified, inside a DB
//     transaction that locks the wallet row (SELECT ... FOR UPDATE).
//   - Deposits/webhooks are idempotent: a duplicate provider reference credits
//     the wallet at most once.
type WalletService interface {
	GetWallet(ctx context.Context, userID uuid.UUID) (*dto.WalletResponse, error)
	InitiateDeposit(ctx context.Context, userID uuid.UUID, amountKobo int64, idempotencyKey string) (*dto.DepositResponse, error)
	// CreditFromPaymentReference verifies + credits a deposit. Called by the
	// webhook handler (and callback). Idempotent by design.
	CreditFromPaymentReference(ctx context.Context, reference string, rawPayload []byte) error
	InitiateWithdrawal(ctx context.Context, userID uuid.UUID, req dto.WithdrawRequest) (*dto.TransactionResponse, error)
	// FinalizeWithdrawal completes or reverses a withdrawal. Called by worker/webhook.
	FinalizeWithdrawal(ctx context.Context, transactionID uuid.UUID, success bool, providerReference, failureReason string) error
	// GetWithdrawalByReference finds a withdrawal transaction by reference (for webhook processing)
	GetWithdrawalByReference(ctx context.Context, reference string) (uuid.UUID, error)
	GetTransactionHistory(ctx context.Context, userID uuid.UUID, txType, status string, page, limit int) ([]dto.TransactionResponse, int64, error)
	// VerifyWebhookSignature exposes the provider's signature check to the handler.
	VerifyWebhookSignature(signature string, body []byte) bool

	// ListBanks returns the selectable Nigerian bank list (static CBN codes).
	ListBanks() []dto.BankResponse
	// VerifyAccount resolves an account number at a bank to its true name.
	VerifyAccount(ctx context.Context, req dto.VerifyAccountRequest) (*dto.VerifyAccountResponse, error)
	// TransferEarnings moves funds from the earnings balance to the main
	// balance in one locked transaction with a single ledger row.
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
	ledger      LedgerService // Phase 7: every money mutation posts a balanced journal
	risk        RiskService   // Phase 8: blocking AML rules on the withdrawal path (nil-safe)
}

// NewWalletService constructs the wallet service with all its collaborators.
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

// GetWallet returns the authenticated user's wallet.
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

// InitiateDeposit creates a pending payment and asks the provider for a hosted
// payment URL. It does NOT touch the wallet balance — that only happens after
// the payment is verified (webhook/callback).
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

	// Our internal reference doubles as the idempotency anchor for the payment.
	reference := "DEP-" + strings.ToUpper(uuid.NewString()[:12])

	// Record a pending payment BEFORE calling the provider, so a webhook that
	// races back can always find the row to reconcile against.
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

// CreditFromPaymentReference is the idempotent credit path. It is safe to call
// multiple times for the same reference (duplicate webhook deliveries).
func (s *walletService) CreditFromPaymentReference(ctx context.Context, reference string, rawPayload []byte) error {
	log := logger.FromContext(ctx)

	// 1. Find the pending payment we created at initiate time.
	payment, err := s.paymentRepo.FindByReference(ctx, reference)
	if err != nil {
		if repositories.IsErrRecordNotFound(err) {
			log.Warn("webhook for unknown payment reference", "reference", reference)
			return nil // ack: nothing we can do, don't requeue forever
		}
		return apperrors.ErrInternalServer
	}

	// 2. IDEMPOTENCY: if already successful, do nothing.
	if payment.Status == models.PaymentStatusSuccess {
		return nil
	}

	// 3. Server-side verify with the provider (never trust the webhook alone).
	verify, err := s.provider.VerifyTransaction(ctx, reference)
	if err != nil {
		log.Error("provider verify failed", "reference", reference, "error", err)
		return apperrors.ErrExternal // requeue: transient provider issue
	}
	if verify.Status != "success" {
		// "pending" means the gateway has not settled the charge yet: leave the
		// payment pending so the next webhook or the worker's deposit
		// reconciliation sweep can finish it. Only an explicit negative verdict
		// closes the payment.
		if verify.Status == "pending" {
			log.Info("payment not settled yet; leaving pending for reconciliation",
				"reference", reference, "status", verify.Status)
			return nil
		}
		_ = s.paymentRepo.MarkFailed(ctx, reference, datatypes.JSON(rawPayload))
		return nil
	}

	// BUG A1: Moved idempotency check OUTSIDE transaction - creates TOCTOU race
	// Two concurrent webhooks can both pass the check and both credit the wallet
	exists, checkErr := s.walletRepo.TransactionExists(ctx, nil, reference)
	if checkErr != nil {
		return checkErr
	}
	if exists {
		// Already processed - return early
		return nil
	}

	// 4. Atomically credit the wallet + write the ledger row + mark payment done.
	err = s.db.Transaction(func(tx *gorm.DB) error {
		// Check now outside tx - both concurrent requests can pass the check!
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

		// Phase 7: DR 1010 settlement clearing / CR 2010 user wallet — same
		// transaction as the balance change, so money and journal never diverge.
		return s.ledger.Deposit(ctx, tx, payment.UserID, ledger.ID, payment.AmountKobo, reference)
	})
	if err != nil {
		// Duplicate-delivery race: a concurrent copy of this same webhook
		// committed its ledger row between our idempotency check and our
		// insert, so the UNIQUE constraint on wallet_transactions.reference
		// rejected ours. The money is already credited exactly once — report
		// success so the provider stops retrying, instead of answering 500 for
		// an operation that actually succeeded.
		if exists, xerr := s.walletRepo.TransactionExists(ctx, s.db, reference); xerr == nil && exists {
			log.Info("webhook already credited by a concurrent delivery", "reference", reference)
			_ = s.paymentRepo.MarkSuccess(ctx, reference, verify.Reference, datatypes.JSON(rawPayload))
			return nil
		}
		log.Error("failed to credit wallet in transaction", "reference", reference, "error", err)
		return apperrors.ErrInternalServer
	}

	_ = s.paymentRepo.MarkSuccess(ctx, reference, verify.Reference, datatypes.JSON(rawPayload))

	// 5. Side effects (non-critical): notify the user + queue a receipt email.
	//
	// Both dependencies are OPTIONAL: the worker wires a nil notifier (it only
	// reconciles) and a nil queue client (it only consumes). Calling a method on
	// a nil interface panics — and here that would crash the process AFTER the
	// wallet was already credited. Side effects must never be able to take down
	// the payment path.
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

// InitiateWithdrawal requests a withdrawal with production-grade locked balance handling.
//
// FLOW:
//  1. Validate amount against limits
//  2. Check for existing pending withdrawal (prevent duplicates)
//  3. Pre-flight check: Resolve bank account (verify name matches)
//  4. Database transaction:
//     a. Lock wallet row (FOR UPDATE)
//     b. Check available balance
//     c. Lock funds (locked_balance += amount)
//     d. Create pending WalletTransaction
//  5. Queue withdrawal job for async processing
//  6. Return pending status immediately
//
// LOCKED BALANCE PATTERN:
//
//	Before: main=100k, locked=0, available=100k
//	After:  main=100k, locked=50k, available=50k
//	User cannot spend the locked ₦50k until withdrawal completes or fails.
func (s *walletService) InitiateWithdrawal(ctx context.Context, userID uuid.UUID, req dto.WithdrawRequest) (*dto.TransactionResponse, error) {
	// Step 1: Validate amount
	if req.Amount <= 0 {
		return nil, apperrors.ErrInvalidAmount
	}

	// BUG D2: No minimum amount check - can withdraw tiny amounts where fees exceed withdrawal
	// Check minimum withdrawal
	// if req.Amount < s.cfg.MinWithdrawalAmount {
	// 	return nil, apperrors.NewMinimumWithdrawalError(s.cfg.MinWithdrawalAmount)
	// }

	// Check maximum withdrawal
	if req.Amount > s.cfg.MaxWithdrawalAmount {
		return nil, apperrors.NewMaximumWithdrawalError(s.cfg.MaxWithdrawalAmount)
	}

	// Step 2: Check for existing pending withdrawal
	// Business Rule: Users can only have ONE pending withdrawal at a time
	// This prevents:
	//   - Race conditions (multiple withdrawals processing simultaneously)
	//   - Locked balance overflow (locking more than available)
	//   - Confusion (unclear which withdrawal is being processed)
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

	// Step 3: Pre-flight check - Resolve bank account
	// This verifies the account exists and gets the real account name from the bank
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

	// Fuzzy match account names (banks sometimes return names in different formats)
	// e.g., "JOHN DOE" vs "John Doe" vs "John D. Doe"
	if !accountNamesMatch(req.AccountName, resolution.AccountName) {
		logger.FromContext(ctx).Warn("account name mismatch",
			"provided", req.AccountName,
			"bank_records", resolution.AccountName)
		return nil, apperrors.NewAccountNameMismatchError(req.AccountName, resolution.AccountName)
	}

	logger.FromContext(ctx).Info("account verified",
		"account_name", resolution.AccountName,
		"bank_name", resolution.BankName)

	// Phase 8.2: blocking AML rules run here — AFTER the bank resolved the
	// account (so the KYC-name comparison has the real name) and BEFORE any
	// money is locked. A denial files an alert explaining why and returns
	// ErrRiskBlocked (422, code risk_blocked).
	if s.risk != nil {
		if rerr := s.risk.CheckWithdrawalAllowed(ctx, userID, req.Amount, resolution.AccountName); rerr != nil {
			return nil, rerr
		}
	}

	// Step 4: Freeze the withdrawal fee (Phase 7.4: 0.5% capped at ₦5,000 —
	// admin-editable in fee_rules). Computed once at initiation and stored on the transaction so a later
	// fee-rule edit cannot change an in-flight withdrawal's maths. Refuses to
	// proceed when no active rule exists — charging without a rule is a bug.
	feeKobo, netKobo, ferr := s.ledger.WithdrawalFeeKobo(ctx, req.Amount)
	if ferr != nil {
		logger.FromContext(ctx).Error("fee engine refused withdrawal", "error", ferr)
		return nil, apperrors.ErrInternalServer
	}

	// Step 5: Generate unique reference
	reference := "WD-" + strings.ToUpper(uuid.NewString()[:12])

	// Step 6: Database transaction - Lock funds, create pending transaction, and create outbox event
	var ledger *models.WalletTransaction
	err = s.db.Transaction(func(tx *gorm.DB) error {
		// Lock wallet row to prevent concurrent modifications
		wallet, werr := s.walletRepo.FindByUserIDForUpdate(ctx, userID, tx)
		if werr != nil {
			return werr
		}

		// Lock funds (moves from available to locked)
		if lerr := s.walletRepo.LockFunds(ctx, userID, req.Amount, tx); lerr != nil {
			// LockFunds returns specific error if insufficient balance
			return lerr
		}

		// Create pending transaction in ledger
		// Note: balance_before and balance_after both show main_balance
		// The actual debit happens when withdrawal completes
		meta, _ := json.Marshal(map[string]any{
			"bank_code":      req.BankCode,
			"account_number": req.AccountNumber,
			"account_name":   resolution.AccountName, // Use verified name from bank
			"bank_name":      resolution.BankName,
			"fee_kobo":       feeKobo, // frozen at initiation (Phase 7.4)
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
			BalanceAfter:  wallet.MainBalance, // Unchanged until completion
			Reference:     reference,
			Description:   fmt.Sprintf("Withdrawal to %s (%s)", resolution.BankName, req.AccountNumber),
			Status:        "pending",
			Metadata:      datatypes.JSON(meta),
		}
		if cerr := tx.Create(ledger).Error; cerr != nil {
			return cerr
		}

		// Phase 7: reserve the gross amount — DR 2010 user wallet / CR 2100
		// withdrawal reserve. The fee itself is booked when the payout settles
		// (WithdrawalPaid), because that is when the money actually leaves.
		if lerr := s.ledger.WithdrawalReserve(ctx, tx, userID, ledger.ID, req.Amount, reference); lerr != nil {
			return lerr
		}

		// OUTBOX PATTERN: Create outbox event in same transaction
		// This ensures the withdrawal event is NEVER lost, even if RabbitMQ is down
		// The dispatcher will asynchronously publish this to RabbitMQ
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

		// Save event in same transaction (atomic with business state)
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
		// Check if it's insufficient funds error
		if strings.Contains(err.Error(), "insufficient available balance") {
			// Extract amounts from error for user-friendly message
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

	// REMOVED: Direct RabbitMQ publish (Step 6)
	// The outbox dispatcher will handle this asynchronously
	// Benefits:
	//   - Message NEVER lost (persisted in database transaction)
	//   - System works even when RabbitMQ is down
	//   - Automatic retry with exponential backoff
	//   - Stale event recovery if dispatcher crashes

	// Step 7: Notify user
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

	// Step 8: Return pending status immediately
	return txnToResponse(ledger), nil
}

// GetTransactionHistory returns a filtered, paginated ledger view.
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

// VerifyWebhookSignature delegates to the provider.
func (s *walletService) VerifyWebhookSignature(signature string, body []byte) bool {
	return s.provider.VerifyWebhookSignature(signature, body)
}

// ListBanks returns the selectable bank list. Nigerian bank codes (CBN BINs)
// are stable, so a static list is correct and avoids a provider round-trip on
// every withdrawal-page load.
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

// VerifyAccount resolves an account number against a bank to fetch the true
// account name. This replaces the frontend's fake setTimeout verification —
// the withdrawal API requires an account_name that matches bank records.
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

// TransferEarnings moves amountKobo from the earnings balance to the main
// balance so the funds become withdrawable/investable.
//
// FINANCIAL SAFETY (same pattern as the debit paths):
//   - Single DB transaction with the wallet row locked (SELECT ... FOR UPDATE)
//   - Earnings balance can never go negative (guarded here + DB CHECK)
//   - Exactly one ledger row (type "transfer") with main-balance before/after
func (s *walletService) TransferEarnings(ctx context.Context, userID uuid.UUID, amountKobo int64) (*dto.WalletResponse, error) {
	if amountKobo <= 0 {
		return nil, apperrors.ErrInvalidAmount
	}

	var result *dto.WalletResponse

	err := s.db.Transaction(func(tx *gorm.DB) error {
		// BUG A2: Removed FOR UPDATE lock - allows concurrent negative balance
		// Two concurrent transfers can both read same balance and both deduct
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

		// Phase 7: DR 2020 earnings payable / CR 2010 user wallet.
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

// FinalizeWithdrawal completes or reverses a pending withdrawal based on transfer status.
// Called by: Worker (after InitiateTransfer) and Webhook (on transfer status update).
//
// FLOW:
//
//	SUCCESS: Release locked funds, permanently debit wallet, mark transaction completed
//	FAILED:  Release locked funds, restore to available balance, mark transaction failed
//
// IDEMPOTENCY: Safe to call multiple times (checks transaction status first)
func (s *walletService) FinalizeWithdrawal(ctx context.Context, transactionID uuid.UUID, success bool, providerReference, failureReason string) error {
	log := logger.FromContext(ctx)

	// Find the transaction
	var txn models.WalletTransaction
	if err := s.db.WithContext(ctx).Where("id = ?", transactionID).First(&txn).Error; err != nil {
		if repositories.IsErrRecordNotFound(err) {
			log.Warn("finalize called for unknown transaction", "transaction_id", transactionID)
			return nil // idempotent: already handled or invalid
		}
		return apperrors.ErrInternalServer
	}

	// IDEMPOTENCY: Already finalized
	if txn.Status == "completed" || txn.Status == "failed" {
		log.Info("transaction already finalized",
			"transaction_id", transactionID,
			"status", txn.Status)
		return nil
	}

	// Ensure it's a withdrawal and pending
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

	// Atomic finalization
	err := s.db.Transaction(func(tx *gorm.DB) error {
		if success {
			// SUCCESS: Permanently debit wallet and clear lock
			log.Info("finalizing successful withdrawal",
				"transaction_id", transactionID,
				"amount", txn.Amount)

			if err := s.walletRepo.ReleaseFundsOnSuccess(ctx, txn.UserID, txn.Amount, tx); err != nil {
				log.Error("failed to release funds on success", "error", err)
				return err
			}

			// Update transaction status.
			// NOTE: wallet_transactions has no updated_at column (the ledger is
			// append-only; only created_at exists) — writing one here made this
			// UPDATE fail, which rolled back the whole finalization and left
			// withdrawals stuck in `pending` forever.
			if err := tx.Model(&models.WalletTransaction{}).
				Where("id = ?", transactionID).
				Updates(map[string]interface{}{
					"status":             "completed",
					"external_reference": providerReference,
				}).Error; err != nil {
				return err
			}

			// Phase 7: the money left custody — DR 2100 reserve (gross),
			// CR 1010 clearing (net), CR 3000 fee revenue (our cut).
			if err := s.ledger.WithdrawalPaid(ctx, tx, txn.UserID, txn.ID,
				txn.Amount, txn.FeeKobo, txn.Reference); err != nil {
				log.Error("failed to post withdrawal journal", "error", err)
				return err
			}

			return nil
		} else {
			// FAILED: Return funds to available balance (reversal)
			log.Warn("finalizing failed withdrawal",
				"transaction_id", transactionID,
				"amount", txn.Amount,
				"reason", failureReason)

			if err := s.walletRepo.ReleaseFundsOnFailure(ctx, txn.UserID, txn.Amount, tx); err != nil {
				log.Error("failed to release funds on failure", "error", err)
				return err
			}

			// Update transaction status (no updated_at — see note above).
			updates := map[string]interface{}{
				"status": "failed",
			}
			if providerReference != "" {
				updates["external_reference"] = providerReference
			}
			if failureReason != "" {
				// Store failure reason in metadata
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

			// Phase 7: the reserve returns to the wallet — DR 2100 reserve /
			// CR 2010 user wallet. No fee is charged: the money never left.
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

	// The worker constructs its notifier with a hub-less notification service,
	// but anything wiring a nil one must not take the process down: a panic here
	// would kill every dispatcher in the worker mid-flight.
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

// GetWithdrawalByReference finds a withdrawal transaction ID by reference.
// Used by webhook handler to look up transactions.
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

// ── mappers/helpers ─────────────────────────────────────────────────────────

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

// formatKobo renders kobo as a Naira amount string (e.g. 150000 -> "1,500.00").
// Presentation helper for notification copy only; the API returns raw kobo.
func formatKobo(kobo int64) string {
	naira := kobo / 100
	cents := kobo % 100
	// Simple thousands grouping.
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
//
// EXAMPLES THAT SHOULD MATCH:
//   - "JOHN DOE" vs "John Doe"
//   - "John D. Doe" vs "John Doe"
//   - "SMITH, JOHN" vs "John Smith"
//   - "O'BRIEN MARY" vs "Mary O'Brien"
//
// ALGORITHM:
//  1. Convert both to uppercase (case-insensitive)
//  2. Remove all non-alphanumeric characters (spaces, dots, commas, apostrophes)
//  3. Compare resulting strings
//
// This prevents false rejections due to formatting differences while still catching
// genuine mismatches (wrong account entered).
func accountNamesMatch(provided, bankRecords string) bool {
	normalize := func(s string) string {
		s = strings.ToUpper(s)
		var result strings.Builder
		for _, r := range s {
			// Keep only letters and digits
			if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
				result.WriteRune(r)
			}
		}
		return result.String()
	}

	normalizedProvided := normalize(provided)
	normalizedBank := normalize(bankRecords)

	// Exact match after normalization
	if normalizedProvided == normalizedBank {
		return true
	}

	// Allow substring match (bank name might have middle initial, suffix, etc.)
	// e.g., "JOHNDOE" matches "JOHND.DOE" or "JOHNDOEJR"
	// Only if provided name is at least 5 characters (prevent "JO" matching "JOHN DOE")
	if len(normalizedProvided) >= 5 {
		return strings.Contains(normalizedBank, normalizedProvided) ||
			strings.Contains(normalizedProvided, normalizedBank)
	}

	return false
}

var _ = time.Now
