package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/mannykings2/propvest-backend/internal/config"
	"github.com/mannykings2/propvest-backend/internal/database"
	"github.com/mannykings2/propvest-backend/internal/dispatcher"
	"github.com/mannykings2/propvest-backend/internal/logger"
	"github.com/mannykings2/propvest-backend/internal/mailer"
	"github.com/mannykings2/propvest-backend/internal/models"
	"github.com/mannykings2/propvest-backend/internal/payments"
	cryptopay "github.com/mannykings2/propvest-backend/internal/payments/crypto"
	"github.com/mannykings2/propvest-backend/internal/queue"
	"github.com/mannykings2/propvest-backend/internal/repositories"
	"github.com/mannykings2/propvest-backend/internal/services"
)

// ═══════════════════════════════════════════════════════════════════════════
// PROPVEST BACKGROUND WORKER
// ═══════════════════════════════════════════════════════════════════════════
//
// PURPOSE:
// This worker processes async jobs that must NOT block HTTP requests:
//   1. Withdrawal processing: Initiates bank transfers via Paystack
//   2. Reconciliation: Polls pending withdrawals (safety net for missed webhooks)
//   3. Email dispatch: Sends transactional emails (deposit receipts, etc.)
//   4. SMS dispatch: Sends SMS notifications
//
// WHY A SEPARATE PROCESS?
// -----------------------
// Bank transfers can take 1-5 minutes to complete. If we did this in the HTTP
// handler, requests would timeout and users would see errors even though the
// withdrawal succeeded. By using a queue + worker, we can:
//   - Return immediately ("Withdrawal initiated")
//   - Process the transfer in the background
//   - Notify user when complete (via webhook or polling)
//
// ARCHITECTURE:
// ------------
// API Process:
//   1. User requests withdrawal
//   2. Lock funds (locked_balance += amount)
//   3. Create pending transaction
//   4. Queue withdrawal message
//   5. Return "pending" status
//
// Worker Process (THIS FILE):
//   1. Consume withdrawal message from queue
//   2. Call Paystack InitiateTransfer API
//   3. Save transfer_code for tracking
//   4. Webhook or polling finalizes the withdrawal
//
// RECONCILIATION:
// --------------
// Webhooks can be missed (network issues, provider downtime). The reconciliation
// worker runs every 5 minutes to:
//   1. Find pending withdrawals older than 10 minutes
//   2. Call VerifyTransfer to check actual status
//   3. Finalize based on current status (success/failed)
//
// GRACEFUL SHUTDOWN:
// -----------------
// Worker listens for SIGINT/SIGTERM and shuts down gracefully:
//   1. Stop accepting new messages
//   2. Finish processing current messages
//   3. Close queue connections
//   4. Close database connections

func main() {
	ctx := context.Background()

	// ═══════════════════════════════════════════════════════════════════════
	// STEP 1: Load Configuration
	// ═══════════════════════════════════════════════════════════════════════
	cfg := config.Load()

	// STEP 2: Initialize Logger
	logger.Init(cfg.AppEnv)
	log := logger.FromContext(ctx)

	log.Info("🚀 PropVest Background Worker starting...")

	if err := cfg.Validate(); err != nil {
		log.Error("invalid configuration", "error", err)
		os.Exit(1)
	}

	log.Info("configuration loaded",
		"env", cfg.AppEnv,
		"payment_provider", cfg.PaymentProvider)

	// Heartbeat file for the container healthcheck (see docker-compose.yml).
	// Started before any dependency so a container that boots is immediately
	// observable as alive.
	stopHeartbeat := startHeartbeat(ctx)
	defer stopHeartbeat()

	// ═══════════════════════════════════════════════════════════════════════
	// STEP 3: Connect to Database
	// ═══════════════════════════════════════════════════════════════════════
	database.Connect(cfg)
	db := database.DB

	if db == nil {
		log.Error("failed to connect to database")
		os.Exit(1)
	}

	defer func() {
		sqlDB, _ := db.DB()
		if sqlDB != nil {
			_ = sqlDB.Close()
		}
	}()

	log.Info("✓ database connected")

	// ═══════════════════════════════════════════════════════════════════════
	// STEP 4: Initialize Payment Provider
	// ═══════════════════════════════════════════════════════════════════════
	provider := payments.NewProvider(cfg)

	log.Info("✓ payment provider initialized", "provider", provider.Name())

	// ═══════════════════════════════════════════════════════════════════════
	// STEP 5: Initialize Repositories
	// ═══════════════════════════════════════════════════════════════════════
	walletRepo := repositories.NewWalletRepository(db)
	userRepo := repositories.NewUserRepository(db)
	paymentRepo := repositories.NewPaymentRepository(db)
	outboxRepo := repositories.NewOutboxRepository(db)

	log.Info("✓ repositories initialized")

	// ═══════════════════════════════════════════════════════════════════════
	// STEP 6: Initialize service dependencies
	// ═══════════════════════════════════════════════════════════════════════
	// The notifier itself is constructed BELOW, once the queue is up, so this
	// step only prepares its repository.
	notificationRepo := repositories.NewNotificationRepository(db)

	// ═══════════════════════════════════════════════════════════════════════
	// STEP 7: Connect to Message Queue
	// ═══════════════════════════════════════════════════════════════════════
	mqClient := queue.New(cfg.RabbitMQURL)
	defer mqClient.Close()

	if !mqClient.Enabled() {
		log.Warn("⚠️ RabbitMQ not available; worker will only run reconciliation")
	} else {
		log.Info("✓ message queue connected")
	}

	// ═══════════════════════════════════════════════════════════════════════
	// STEP 7.1: Initialize wallet service WITH a real notifier
	// ═══════════════════════════════════════════════════════════════════════
	// The worker is the process that finalises reconciled withdrawals and
	// credits reconciled deposits — exactly the moments a user most needs a
	// notification. It used to be wired a nil notifier, which (a) meant those
	// notifications never existed and (b) PANICKED the whole worker the first
	// time it finalised a transfer, taking every dispatcher down with it.
	//
	// hub=nil is deliberate: the worker owns no WebSocket connections, so the
	// realtime push goes out over QueueRealtimePush for the API process to relay.
	notifier := services.NewNotificationService(notificationRepo, nil, mqClient)

	// Phase 7 (Money layer): the worker posts journals too (it finalises
	// withdrawals and reconciles deposits), so it needs the same seeded ledger.
	ledgerService := services.NewLedgerService(db)
	if err := ledgerService.EnsureChartOfAccounts(context.Background()); err != nil {
		log.Error("failed to seed chart of accounts", "error", err)
		os.Exit(1)
	}
	if err := services.EnsureFeeRules(context.Background(), db); err != nil {
		log.Error("failed to seed fee rules", "error", err)
		os.Exit(1)
	}

	// Phase 8 (Risk layer): AML rule engine. Needs the audit trail for its
	// triage writes; the scan worker below runs monitoring rules + the CTR
	// daily scan on a ticker.
	riskRepo := repositories.NewRiskRepository(db)
	riskService := services.NewRiskService(riskRepo, userRepo,
		services.NewAuditService(repositories.NewAuditRepository(db)), db)
	if err := riskService.EnsureRules(context.Background()); err != nil {
		log.Error("failed to verify risk rules", "error", err)
		os.Exit(1)
	}

	walletService := services.NewWalletService(
		walletRepo,
		userRepo,
		paymentRepo,
		outboxRepo,
		provider,
		notifier,
		mqClient, // publishes deposit receipts / realtime pushes it originates
		cfg,
		db,
		ledgerService,
		riskService, // Phase 8.2: blocking rules on the withdrawal path
	)

	log.Info("✓ services initialized")

	// ═══════════════════════════════════════════════════════════════════════
	// STEP 7.5: Start Outbox Dispatcher (CRITICAL)
	// ═══════════════════════════════════════════════════════════════════════
	// The dispatcher polls outbox_events and publishes to RabbitMQ.
	// This is the HEART of the outbox pattern - without it, events stay in the database.
	//
	// Why here? The dispatcher needs RabbitMQ to publish events. If RabbitMQ is down,
	// events accumulate in the database and will be published when RabbitMQ comes back.
	if mqClient.Enabled() {
		hostname, _ := os.Hostname()
		instanceID := fmt.Sprintf("worker-%s-%d", hostname, os.Getpid())

		dispatcher := dispatcher.NewOutboxDispatcher(outboxRepo, mqClient, instanceID)
		dispatcher.Start(ctx)
		defer dispatcher.Stop()

		log.Info("✓ outbox dispatcher started", "instance_id", instanceID)
	} else {
		log.Warn("⚠️ outbox dispatcher NOT started - RabbitMQ unavailable",
			"impact", "withdrawal events will not be processed until RabbitMQ is available")
	}

	// ═══════════════════════════════════════════════════════════════════════
	// STEP 8: Start Withdrawal Processor
	// ═══════════════════════════════════════════════════════════════════════
	if mqClient.Enabled() {
		startWithdrawalProcessor(ctx, mqClient, provider, walletService, db)
		log.Info("✓ withdrawal processor started")
	}

	// ═══════════════════════════════════════════════════════════════════════
	// STEP 9: Start Email Dispatchers (transactional email + receipts)
	// ═══════════════════════════════════════════════════════════════════════
	// The mailer is chosen by config (SMTP/Brevo in production, mock in dev),
	// exactly like the API process — so a verification link the API enqueues and
	// a receipt this worker enqueues go out over the same channel.
	if mqClient.Enabled() {
		sender := mailer.New(cfg)
		startEmailDispatcher(ctx, mqClient, sender)
		log.Info("✓ email dispatcher started")

		startReceiptDispatcher(ctx, mqClient, sender)
		log.Info("✓ deposit receipt dispatcher started")

		startBusinessEventDispatcher(ctx, mqClient, notifier)
		log.Info("✓ business event dispatcher started")
	}

	// ═══════════════════════════════════════════════════════════════════════
	// STEP 10: Start SMS Dispatcher (out of launch scope — logs, never sends)
	// ═══════════════════════════════════════════════════════════════════════
	if mqClient.Enabled() {
		startSMSDispatcher(ctx, mqClient)
		log.Info("✓ SMS dispatcher started (launch scope: disabled, messages logged not sent)")
	}

	// ═══════════════════════════════════════════════════════════════════════
	// STEP 11: Start Reconciliation Worker
	// ═══════════════════════════════════════════════════════════════════════
	stopReconciliation := startReconciliationWorker(ctx, db, provider, walletService)
	defer stopReconciliation()

	log.Info("✓ reconciliation worker started")

	// Phase 7.6/7.7: nightly trust reconciliation + hourly fee sweep. Runs
	// immediately on boot so a restarted worker proves the books right away.
	stopLedgerTrust := startLedgerTrustWorker(ctx, ledgerService)
	defer stopLedgerTrust()

	log.Info("✓ ledger trust worker started (fee sweep hourly, reconciliation nightly)")

	// Phase 7.5/7.9: automatic Paystack settlement import. No settlement
	// webhook exists, so batches arrive by polling — at boot (catch-up) and
	// every 6 hours, deduped by external_ref. Mock provider → no feed → the
	// pass logs "provider does not expose settlement reports" and moves on.
	settlementFetcher, _ := provider.(payments.SettlementFetcher)
	financeService := services.NewFinanceService(db, paymentRepo, ledgerService, settlementFetcher,
		services.NewAuditService(repositories.NewAuditRepository(db)))
	stopSettlementImport := startSettlementImportWorker(ctx, financeService)
	defer stopSettlementImport()

	log.Info("✓ settlement import worker started (boot + every 6h, 7-day lookback)")

	// Phase 9: privacy sweeper — expires data-export bundles (24h window, PII
	// wiped) and executes erasure requests whose 30-day grace has ended.
	privacyService := services.NewPrivacyService(db, nil, services.NewAuditService(repositories.NewAuditRepository(db)), cfg.JWTSecret).
		WithKYCCipher(cfg.KYCEncryptionKey)
	// Email links built by worker-sent mail (export ready, notifications)
	// must target the SPA origin, same as the API process.
	frontendURL := cfg.FrontendURL
	if frontendURL == "" {
		frontendURL = cfg.BaseURL
	}
	services.SetFrontendURL(frontendURL)
	services.SetUnsubscribeTokenFn(privacyService.UnsubscribeToken)
	stopPrivacySweep := startPrivacySweeper(ctx, privacyService)
	defer stopPrivacySweep()

	log.Info("✓ privacy sweeper started (export expiry + erasure execution, daily)")

	// Phase 8: AML monitoring scan (every 5 min) + CTR daily scan (hourly,
	// idempotent by unique key). Runs immediately on boot.
	stopRisk := startRiskWorker(ctx, riskService)
	defer stopRisk()

	log.Info("✓ risk worker started (AML scan every 5m, CTR scan hourly)")

	// Sepolia crypto deposit watcher — only when explicitly enabled.
	if cfg.CryptoEnabled {
		cryptoRepo := repositories.NewCryptoRepository(db)
		cryptoService := services.NewCryptoService(cfg, db, cryptoRepo, walletRepo, ledgerService, cryptopay.NewClient(cfg.CryptoRPCURL))
		stopCrypto := startCryptoWatcher(ctx, cfg, cryptoService)
		defer stopCrypto()
		log.Info("✓ crypto watcher started (Sepolia test mode)")
	}

	// ═══════════════════════════════════════════════════════════════════════
	// STEP 12: Wait for Shutdown Signal
	// ═══════════════════════════════════════════════════════════════════════
	log.Info("✅ Worker is running. Press Ctrl+C to stop.")

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Info("🛑 Shutting down worker gracefully...")
	log.Info("👋 Worker stopped")
}

// ═══════════════════════════════════════════════════════════════════════════
// WITHDRAWAL PROCESSOR
// ═══════════════════════════════════════════════════════════════════════════

// startWithdrawalProcessor consumes withdrawal messages and initiates bank transfers.
func startWithdrawalProcessor(
	ctx context.Context,
	mq *queue.Client,
	provider payments.Provider,
	walletService services.WalletService,
	db *gorm.DB,
) {
	mq.Consume(queue.QueueWithdrawalProcess, func(ctx context.Context, body []byte) error {
		log := logger.FromContext(ctx)

		// Parse message
		var msg queue.WithdrawalMessage
		if err := json.Unmarshal(body, &msg); err != nil {
			log.Error("invalid withdrawal message", "error", err)
			return nil // Don't requeue invalid messages
		}

		// Parse UUIDs
		transactionID, err := uuid.Parse(msg.TransactionID)
		if err != nil {
			log.Error("invalid transaction ID", "transaction_id", msg.TransactionID, "error", err)
			return nil
		}

		_ = msg.UserID // Suppress unused warning

		log.Info("🏦 processing withdrawal",
			"transaction_id", transactionID,
			"amount", msg.AmountKobo,
			"reference", msg.Reference)

		// ───────────────────────────────────────────────────────────────────
		// STEP 1: Fetch transaction details
		// ───────────────────────────────────────────────────────────────────
		var txn models.WalletTransaction
		if err := db.Where("id = ?", transactionID).First(&txn).Error; err != nil {
			log.Error("transaction not found", "transaction_id", transactionID, "error", err)
			return nil // Don't requeue if transaction doesn't exist
		}

		// Check if already processed
		if txn.Status != "pending" {
			log.Info("transaction already processed",
				"transaction_id", transactionID,
				"status", txn.Status)
			return nil
		}

		// ───────────────────────────────────────────────────────────────────
		// STEP 2: Extract bank details from metadata
		// ───────────────────────────────────────────────────────────────────
		var metadata map[string]interface{}
		if err := json.Unmarshal(txn.Metadata, &metadata); err != nil {
			log.Error("failed to parse transaction metadata", "error", err)
			return fmt.Errorf("invalid metadata: %w", err) // Requeue
		}

		bankCode, _ := metadata["bank_code"].(string)
		accountNumber, _ := metadata["account_number"].(string)
		accountName, _ := metadata["account_name"].(string)

		if bankCode == "" || accountNumber == "" {
			log.Error("missing bank details in transaction", "transaction_id", transactionID)
			// Finalize as failed - can't process without bank details
			_ = walletService.FinalizeWithdrawal(ctx, transactionID, false, "", "Missing bank account details")
			return nil
		}

		// ───────────────────────────────────────────────────────────────────
		// STEP 3: Initiate transfer with Paystack
		// ───────────────────────────────────────────────────────────────────
		transferReq := &payments.TransferRequest{
			Amount:        msg.AmountKobo,
			AccountNumber: accountNumber,
			AccountName:   accountName,
			BankCode:      bankCode,
			Reference:     msg.Reference,
			Reason:        "Wallet withdrawal",
			Currency:      "NGN",
		}

		result, err := provider.InitiateTransfer(ctx, transferReq)
		if err != nil {
			log.Error("transfer initiation failed",
				"transaction_id", transactionID,
				"error", err)
			// Requeue for retry (might be temporary provider issue)
			return fmt.Errorf("transfer failed: %w", err)
		}

		log.Info("transfer initiated",
			"transaction_id", transactionID,
			"transfer_code", result.TransferCode,
			"status", result.Status)

		// ───────────────────────────────────────────────────────────────────
		// STEP 4: Save transfer code to transaction
		// ───────────────────────────────────────────────────────────────────
		if err := db.Model(&models.WalletTransaction{}).
			Where("id = ?", transactionID).
			Update("external_reference", result.TransferCode).Error; err != nil {
			log.Error("failed to save transfer code", "error", err)
			// Don't fail the job - transfer is initiated, we just couldn't save the code
		}

		// ───────────────────────────────────────────────────────────────────
		// STEP 5: Finalize immediately if already completed/failed
		// ───────────────────────────────────────────────────────────────────
		switch result.Status {
		case "success":
			log.Info("transfer completed immediately", "transaction_id", transactionID)
			_ = walletService.FinalizeWithdrawal(ctx, transactionID, true, result.TransferCode, "")
		case "failed":
			log.Warn("transfer failed immediately",
				"transaction_id", transactionID,
				"reason", result.FailureReason)
			_ = walletService.FinalizeWithdrawal(ctx, transactionID, false, result.TransferCode, result.FailureReason)
		case "pending":
			log.Info("transfer pending, will be finalized by webhook or reconciliation",
				"transaction_id", transactionID)
			// Webhook or reconciliation worker will finalize later
		}

		return nil // Success - message processed
	})
}

// ═══════════════════════════════════════════════════════════════════════════
// RECONCILIATION WORKER
// ═══════════════════════════════════════════════════════════════════════════

// startReconciliationWorker polls pending withdrawals and verifies their status.
// This is a safety net for missed webhooks.
func startReconciliationWorker(
	ctx context.Context,
	db *gorm.DB,
	provider payments.Provider,
	walletService services.WalletService,
) func() {
	ticker := time.NewTicker(5 * time.Minute)
	done := make(chan struct{})

	go func() {
		// Run immediately on startup
		reconcilePendingWithdrawals(ctx, db, provider, walletService)
		reconcilePendingDeposits(ctx, db, walletService)

		// Then run every 5 minutes
		for {
			select {
			case <-ticker.C:
				reconcilePendingWithdrawals(ctx, db, provider, walletService)
				reconcilePendingDeposits(ctx, db, walletService)
			case <-done:
				ticker.Stop()
				return
			}
		}
	}()

	// Return stop function
	return func() {
		close(done)
	}
}

// reconcilePendingWithdrawals finds stale pending withdrawals and checks their status.
func reconcilePendingWithdrawals(
	ctx context.Context,
	db *gorm.DB,
	provider payments.Provider,
	walletService services.WalletService,
) {
	log := logger.FromContext(ctx)
	log.Info("🔄 running reconciliation check...")

	// Find pending withdrawals older than 10 minutes
	// (give webhook a chance to arrive first)
	cutoff := time.Now().Add(-10 * time.Minute)

	var txns []models.WalletTransaction
	err := db.Where("type = ? AND status = ? AND created_at < ?",
		"withdrawal", "pending", cutoff).
		Find(&txns).Error

	if err != nil {
		log.Error("reconciliation query failed", "error", err)
		return
	}

	if len(txns) == 0 {
		log.Info("✓ no pending withdrawals to reconcile")
		return
	}

	log.Info("found pending withdrawals", "count", len(txns))

	for _, txn := range txns {
		// Skip if no transfer code (transfer not yet initiated)
		if txn.ExternalReference == nil || *txn.ExternalReference == "" {
			log.Warn("skipping transaction without transfer code",
				"transaction_id", txn.ID,
				"reference", txn.Reference)
			continue
		}

		log.Info("verifying withdrawal status",
			"transaction_id", txn.ID,
			"reference", txn.Reference,
			"transfer_code", *txn.ExternalReference)

		// Verify current status with provider
		result, err := provider.VerifyTransfer(ctx, *txn.ExternalReference)
		if err != nil {
			log.Error("verification failed",
				"transaction_id", txn.ID,
				"error", err)
			continue
		}

		log.Info("transfer status verified",
			"transaction_id", txn.ID,
			"status", result.Status)

		// Finalize based on status
		switch result.Status {
		case "success":
			log.Info("reconciling successful transfer", "transaction_id", txn.ID)
			if err := walletService.FinalizeWithdrawal(ctx, txn.ID, true, result.TransferCode, ""); err != nil {
				log.Error("finalization failed", "transaction_id", txn.ID, "error", err)
			}

		case "failed", "reversed":
			reason := result.FailureReason
			if reason == "" {
				reason = fmt.Sprintf("Transfer %s", result.Status)
			}
			log.Warn("reconciling failed transfer",
				"transaction_id", txn.ID,
				"reason", reason)
			if err := walletService.FinalizeWithdrawal(ctx, txn.ID, false, result.TransferCode, reason); err != nil {
				log.Error("finalization failed", "transaction_id", txn.ID, "error", err)
			}

		case "pending":
			log.Info("transfer still pending", "transaction_id", txn.ID)
			// Still pending - will check again next cycle

		default:
			log.Warn("unknown transfer status",
				"transaction_id", txn.ID,
				"status", result.Status)
		}
	}

	log.Info("✓ reconciliation complete")
}

// reconcilePendingDeposits recovers deposits whose webhook never arrived.
//
// WHY THIS EXISTS: webhooks are best-effort — the provider may have been unable
// to reach us (local dev, network blip, deploy window). A deposit that stays
// `pending` forever means the user paid and the wallet never credited.
//
// HOW IT IS SAFE: CreditFromPaymentReference re-verifies the charge with the
// provider itself (it never trusts this sweep), locks the wallet, and skips any
// ledger row whose reference already exists — so a webhook racing this loop
// still credits exactly once. Payments the provider reports as still pending
// are simply left for the next cycle.
func reconcilePendingDeposits(
	ctx context.Context,
	db *gorm.DB,
	walletService services.WalletService,
) {
	log := logger.FromContext(ctx)

	// Give the provider's webhook plenty of time to arrive first.
	cutoff := time.Now().Add(-10 * time.Minute)

	var pending []models.Payment
	if err := db.Where("channel = ? AND status = ? AND created_at < ?",
		models.PaymentChannelDeposit, models.PaymentStatusPending, cutoff).
		Find(&pending).Error; err != nil {
		log.Error("deposit reconciliation query failed", "error", err)
		return
	}

	if len(pending) == 0 {
		log.Info("✓ no pending deposits to reconcile")
		return
	}

	log.Info("found pending deposits", "count", len(pending))

	for _, p := range pending {
		if err := walletService.CreditFromPaymentReference(ctx, p.Reference, nil); err != nil {
			log.Error("deposit reconciliation failed",
				"reference", p.Reference, "error", err)
			continue
		}
		log.Info("deposit reconciled", "reference", p.Reference, "amount_kobo", p.AmountKobo)
	}
}
