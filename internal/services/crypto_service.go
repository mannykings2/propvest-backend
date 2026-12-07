package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/mannykings2/propvest-backend/internal/config"
	"github.com/mannykings2/propvest-backend/internal/dto"
	apperrors "github.com/mannykings2/propvest-backend/internal/errors"
	"github.com/mannykings2/propvest-backend/internal/logger"
	"github.com/mannykings2/propvest-backend/internal/models"
	"github.com/mannykings2/propvest-backend/internal/payments/crypto"
	"github.com/mannykings2/propvest-backend/internal/repositories"
)

// ErrCryptoDisabled is returned by every method when CRYPTO_ENABLED is false.
var ErrCryptoDisabled = errors.New("crypto deposits are disabled")

// CryptoService is the Sepolia test-mode deposit watcher's business layer.
//
// It mirrors the Paystack deposit path's shape — pending record → observe →
// verify → credit — but the "observe" step reads the chain directly instead of
// trusting a webhook payload.
type CryptoService interface {
	Enabled() bool
	Address(ctx context.Context, userID uuid.UUID) (*dto.CryptoAddressResponse, error)
	ListDeposits(ctx context.Context, userID uuid.UUID, page, limit int) (*dto.CryptoDepositListResponse, error)
	// ScanOnce advances the chain cursor and inserts candidate deposits.
	// Returns the number of new rows inserted.
	ScanOnce(ctx context.Context) (int, error)
	// ConfirmPending moves deposits from pending to credited when they have
	// enough confirmations. Returns the number credited this run.
	ConfirmPending(ctx context.Context) (int, error)
	// ListAll is the admin queue view.
	ListAll(ctx context.Context, status string, page, limit int) (*dto.CryptoDepositListResponse, error)
	// Rescan rewinds the cursor so the next ScanOnce re-reads recent history.
	Rescan(ctx context.Context) error
}

type cryptoService struct {
	cfg        *config.Config
	db         *gorm.DB
	repo       repositories.CryptoRepository
	walletRepo repositories.WalletRepository
	ledger     LedgerService
	client     *crypto.Client

	// cached token decimals — immutable for a given contract.
	decimalsMu sync.Mutex
	decimals   int
	decimalsOK bool
}

// NewCryptoService wires the service. client may be nil when disabled.
func NewCryptoService(
	cfg *config.Config,
	db *gorm.DB,
	repo repositories.CryptoRepository,
	walletRepo repositories.WalletRepository,
	ledger LedgerService,
	client *crypto.Client,
) CryptoService {
	return &cryptoService{
		cfg:        cfg,
		db:         db,
		repo:       repo,
		walletRepo: walletRepo,
		ledger:     ledger,
		client:     client,
	}
}

func (s *cryptoService) Enabled() bool {
	return s.cfg != nil && s.cfg.CryptoEnabled && s.client != nil && s.client.Enabled()
}

func (s *cryptoService) network() string {
	if s.cfg == nil || s.cfg.CryptoNetwork == "" {
		return "sepolia"
	}
	return strings.ToLower(strings.TrimSpace(s.cfg.CryptoNetwork))
}

// tokenDecimals returns the configured token's decimals, cached across calls.
func (s *cryptoService) tokenDecimals(ctx context.Context) int {
	s.decimalsMu.Lock()
	defer s.decimalsMu.Unlock()
	if s.decimalsOK {
		return s.decimals
	}
	if s.client != nil {
		if d, err := s.client.ERC20Decimals(ctx, s.cfg.CryptoTokenContract); err == nil && d > 0 {
			s.decimals = d
			s.decimalsOK = true
			return d
		}
	}
	// USDC has 6 decimals; this is only a display fallback.
	s.decimals = 6
	s.decimalsOK = true
	return 6
}

// ── Address ────────────────────────────────────────────────────────────────

func (s *cryptoService) Address(ctx context.Context, userID uuid.UUID) (*dto.CryptoAddressResponse, error) {
	if !s.Enabled() {
		return nil, ErrCryptoDisabled
	}
	network := s.network()

	// Find or create the address. The repository's CreateAddress is idempotent on
	// conflict, so two concurrent "show me my address" requests cannot
	// surface a unique-violation error.
	address, err := s.repo.FindAddress(ctx, userID, network)
	if err != nil {
		if !repositories.IsErrRecordNotFound(err) {
			return nil, apperrors.ErrInternalServer
		}
		derived := crypto.DeriveAddress(s.cfg.CryptoAddressSalt, network, userID)
		created := &models.CryptoDepositAddress{
			UserID:  userID,
			Network: network,
			Address: derived,
		}
		if err := s.repo.CreateAddress(ctx, created); err != nil {
			return nil, apperrors.ErrInternalServer
		}
		address, err = s.repo.FindAddress(ctx, userID, network)
		if err != nil {
			return nil, apperrors.ErrInternalServer
		}
	}

	decimals := s.tokenDecimals(ctx)
	minKobo := s.cfg.CryptoMinDepositUSDC * s.cfg.CryptoKoboPerUSDC * 100
	_ = minKobo

	return &dto.CryptoAddressResponse{
		Network:        network,
		ChainID:        s.cfg.CryptoChainID,
		Address:        address.Address,
		Asset:          s.cfg.CryptoAsset,
		TokenContract:  s.cfg.CryptoTokenContract,
		Decimals:       decimals,
		Confirmations:  s.cfg.CryptoConfirmations,
		MinDepositUSDC: strconv.FormatInt(s.cfg.CryptoMinDepositUSDC, 10),
		MaxDepositUSDC: strconv.FormatInt(s.cfg.CryptoMaxDepositUSDC, 10),
		KoboPerUSDC:    s.cfg.CryptoKoboPerUSDC,
		TestMode:       true,
		Notice:         "Test funds only — Sepolia USDC has no monetary value. Send only test USDC from a Sepolia wallet.",
	}, nil
}

// ── User-facing history ────────────────────────────────────────────────────

func (s *cryptoService) ListDeposits(ctx context.Context, userID uuid.UUID, page, limit int) (*dto.CryptoDepositListResponse, error) {
	if !s.Enabled() {
		return nil, ErrCryptoDisabled
	}
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	deposits, total, err := s.repo.ListDepositsByUser(ctx, userID, limit, (page-1)*limit)
	if err != nil {
		return nil, apperrors.ErrInternalServer
	}
	out := make([]dto.CryptoDepositResponse, 0, len(deposits))
	for i := range deposits {
		out = append(out, s.toResponse(&deposits[i]))
	}
	return &dto.CryptoDepositListResponse{
		Deposits: out,
		Total:    total,
		Page:     page,
		PageSize: limit,
	}, nil
}

// ── Admin queue ────────────────────────────────────────────────────────────

func (s *cryptoService) ListAll(ctx context.Context, status string, page, limit int) (*dto.CryptoDepositListResponse, error) {
	if !s.Enabled() {
		return nil, ErrCryptoDisabled
	}
	if page < 1 {
		page = 1
	}
	if limit < 1 || limit > 100 {
		limit = 20
	}
	deposits, total, err := s.repo.ListDeposits(ctx, status, limit, (page-1)*limit)
	if err != nil {
		return nil, apperrors.ErrInternalServer
	}
	out := make([]dto.CryptoDepositResponse, 0, len(deposits))
	for i := range deposits {
		out = append(out, s.toResponse(&deposits[i]))
	}
	return &dto.CryptoDepositListResponse{
		Deposits: out,
		Total:    total,
		Page:     page,
		PageSize: limit,
	}, nil
}

func (s *cryptoService) toResponse(d *models.CryptoDeposit) dto.CryptoDepositResponse {
	resp := dto.CryptoDepositResponse{
		ID:                    d.ID,
		Network:               d.Network,
		Asset:                 d.Asset,
		Address:               d.Address,
		TxHash:                d.TxHash,
		LogIndex:              d.LogIndex,
		BlockNumber:           d.BlockNumber,
		UsdcAmount:            d.UsdcAmount,
		KoboCredited:          d.KoboCredited,
		Confirmations:         d.Confirmations,
		RequiredConfirmations: s.cfg.CryptoConfirmations,
		Status:                d.Status,
		Reason:                derefString(d.Reason),
		TestMode:              d.TestMode,
		ExplorerURL:           "https://sepolia.etherscan.io/tx/" + d.TxHash,
		CreatedAt:             d.CreatedAt,
		UpdatedAt:             d.UpdatedAt,
	}

	// Depositor identity — projected only when the repository preloaded User
	// (the admin queue). The per-user history does not preload it, so this
	// stays nil there and the field is omitted from the JSON entirely.
	if d.User.ID != uuid.Nil {
		resp.User = &dto.CryptoDepositUserSummary{
			ID:       d.User.ID,
			FullName: d.User.FullName,
			Email:    d.User.Email,
		}
	}

	return resp
}

// ── Scan ───────────────────────────────────────────────────────────────────

// ScanOnce advances the cursor and inserts candidate deposits.
//
// The chunk size (2000 blocks) keeps each eth_getLogs response small enough
// that a busy Sepolia window does not blow past the RPC provider's response cap.
func (s *cryptoService) ScanOnce(ctx context.Context) (int, error) {
	if !s.Enabled() {
		return 0, ErrCryptoDisabled
	}
	log := logger.FromContext(ctx)
	network := s.network()

	head, err := s.client.HeadBlock(ctx)
	if err != nil {
		return 0, fmt.Errorf("crypto: head block: %w", err)
	}

	cursor, err := s.repo.GetCursor(ctx, network)
	if err != nil && !repositories.IsErrRecordNotFound(err) {
		return 0, err
	}
	from := head - s.cfg.CryptoScanLookbackBlocks + 1
	if from < 0 {
		from = 0
	}
	if cursor != nil && cursor.LastBlock >= from {
		from = cursor.LastBlock + 1
	}
	if from > head {
		return 0, nil
	}

	addresses, err := s.repo.ListAddresses(ctx, network)
	if err != nil {
		return 0, err
	}
	// Even with no users we still advance the cursor — otherwise a freshly
	// enabled deployment would scan from the lookback window forever.
	if len(addresses) == 0 {
		return 0, s.repo.SaveCursor(ctx, network, head)
	}

	decimals := s.tokenDecimals(ctx)
	maxKobo := s.cfg.CryptoMaxDepositUSDC * s.cfg.CryptoKoboPerUSDC * 100
	minKobo := s.cfg.CryptoMinDepositUSDC * s.cfg.CryptoKoboPerUSDC * 100

	inserted := 0
	const chunk = 2000
	for start := from; start <= head; start += chunk {
		end := start + chunk - 1
		if end > head {
			end = head
		}

		for _, addr := range addresses {
			logs, err := s.client.TransferLogs(ctx, start, end, addr.Address)
			if err != nil {
				log.Error("crypto: transfer log scan failed",
					"address", addr.Address, "from", start, "to", end, "error", err)
				return inserted, fmt.Errorf("crypto: getLogs: %w", err)
			}
			for _, l := range logs {
				if l.Removed {
					continue
				}
				if !strings.EqualFold(l.To, addr.Address) {
					continue
				}

				units, ok := new(big.Int).SetString(l.AmountUnits, 10)
				if !ok {
					continue
				}
				usdc := crypto.FormatUnits(units, decimals)
				kobo := crypto.KoboFromUnits(units, decimals, s.cfg.CryptoKoboPerUSDC)

				status := models.CryptoDepositPending
				var reason *string
				if !strings.EqualFold(l.Contract, s.cfg.CryptoTokenContract) {
					status = models.CryptoDepositIgnored
					r := fmt.Sprintf("unsupported token contract %s (only %s is accepted)", l.Contract, s.cfg.CryptoTokenContract)
					reason = &r
				} else if kobo == 0 || kobo < minKobo {
					status = models.CryptoDepositIgnored
					r := fmt.Sprintf("amount %s USDC is below the minimum deposit of %d USDC", usdc, s.cfg.CryptoMinDepositUSDC)
					reason = &r
				} else if kobo > maxKobo {
					status = models.CryptoDepositIgnored
					r := fmt.Sprintf("amount %s USDC exceeds the test-mode cap of %d USDC", usdc, s.cfg.CryptoMaxDepositUSDC)
					reason = &r
				}

				rawJSON, _ := json.Marshal(l)
				deposit := &models.CryptoDeposit{
					UserID:        addr.UserID,
					Network:       network,
					Address:       addr.Address,
					Asset:         s.cfg.CryptoAsset,
					Contract:      stringPtr(l.Contract),
					TxHash:        l.TxHash,
					LogIndex:      l.LogIndex,
					BlockNumber:   l.BlockNumber,
					AmountUnits:   l.AmountUnits,
					UsdcAmount:    usdc,
					KoboCredited:  0,
					Confirmations: 0,
					Status:        status,
					Reason:        reason,
					PaymentID:     nil,
					TestMode:      true,
					Raw:           rawJSON,
				}
				// Only pending rows count as "new" for the return value; ignored
				// rows are still new observations worth reporting.
				created, err := s.repo.CreateDeposit(ctx, deposit)
				if err != nil {
					log.Error("crypto: insert deposit failed", "tx", l.TxHash, "error", err)
					continue
				}
				if created {
					inserted++
				}
			}
		}

		if err := s.repo.SaveCursor(ctx, network, end); err != nil {
			log.Error("crypto: save cursor failed", "block", end, "error", err)
			return inserted, fmt.Errorf("crypto: save cursor: %w", err)
		}
	}

	log.Info("crypto: scan complete", "from", from, "to", head, "new", inserted)
	return inserted, nil
}

// ── Confirm + credit ───────────────────────────────────────────────────────

// ConfirmPending moves deposits that have enough confirmations to `credited`,
// posting the wallet credit + balanced journal inside one transaction.
func (s *cryptoService) ConfirmPending(ctx context.Context) (int, error) {
	if !s.Enabled() {
		return 0, ErrCryptoDisabled
	}
	log := logger.FromContext(ctx)
	network := s.network()

	pending, err := s.repo.ListPendingDeposits(ctx, network, 50)
	if err != nil {
		return 0, err
	}
	if len(pending) == 0 {
		return 0, nil
	}

	head, err := s.client.HeadBlock(ctx)
	if err != nil {
		return 0, fmt.Errorf("crypto: head block: %w", err)
	}

	credited := 0
	for i := range pending {
		d := &pending[i]

		receipt, err := s.client.TransactionReceipt(ctx, d.TxHash)
		if errors.Is(err, crypto.ErrNotFound) {
			// The receipt is gone — a reorg removed the block. Mark orphaned
			// only once the deposit is old enough that this is unlikely to be
			// RPC lag.
			if time.Since(d.CreatedAt) >= 30*time.Minute {
				if merr := s.markStatus(ctx, d.ID, models.CryptoDepositOrphaned,
					stringPtr("transaction receipt no longer on chain (reorg)")); merr != nil {
					log.Error("crypto: mark orphaned failed", "id", d.ID, "error", merr)
				}
			}
			continue
		}
		if err != nil {
			log.Error("crypto: receipt fetch failed", "tx", d.TxHash, "error", err)
			continue
		}

		// The exact log we recorded must still be in the receipt.
		found := false
		for _, l := range receipt.Logs {
			if l.LogIndex == d.LogIndex && strings.EqualFold(l.To, d.Address) {
				found = true
				break
			}
		}
		if !found {
			_ = s.markStatus(ctx, d.ID, models.CryptoDepositOrphaned,
				stringPtr("transfer log no longer present in receipt (reorg)"))
			continue
		}
		if receipt.Status != "0x1" {
			_ = s.markStatus(ctx, d.ID, models.CryptoDepositIgnored,
				stringPtr("transaction reverted on chain"))
			continue
		}

		confs := int(head - receipt.BlockNumber + 1)
		if confs < 0 {
			confs = 0
		}
		if err := s.updateConfirmations(ctx, d.ID, confs); err != nil {
			log.Error("crypto: update confirmations failed", "id", d.ID, "error", err)
			continue
		}

		if confs < s.cfg.CryptoConfirmations {
			continue
		}

		// Mark confirmed, then credit.
		if err := s.markStatus(ctx, d.ID, models.CryptoDepositConfirmed, nil); err != nil {
			log.Error("crypto: mark confirmed failed", "id", d.ID, "error", err)
			continue
		}
		if err := s.credit(ctx, d); err != nil {
			log.Error("crypto: credit failed", "id", d.ID, "error", err)
			// Leave it confirmed so the next run retries the credit.
			continue
		}
		credited++
	}

	if credited > 0 {
		log.Info("crypto: credited deposits", "count", credited)
	}
	return credited, nil
}

// credit posts the wallet credit + balanced journal + payments row for one
// confirmed deposit. Idempotent: a deposit already credited is a no-op.
func (s *cryptoService) credit(ctx context.Context, d *models.CryptoDeposit) error {
	log := logger.FromContext(ctx)

	units, ok := new(big.Int).SetString(d.AmountUnits, 10)
	if !ok {
		return fmt.Errorf("crypto: invalid amount units %q", d.AmountUnits)
	}
	kobo := crypto.KoboFromUnits(units, s.tokenDecimals(ctx), s.cfg.CryptoKoboPerUSDC)
	if kobo <= 0 {
		return s.markStatus(ctx, d.ID, models.CryptoDepositIgnored,
			stringPtr("credited amount rounds to zero kobo"))
	}

	reference := fmt.Sprintf("CRY-%s-%d", strings.ToUpper(trim0xPrefix(d.TxHash)[:12]), d.LogIndex)

	return s.db.Transaction(func(tx *gorm.DB) error {
		// Re-check under lock: another process may have credited this deposit
		// between our list and now.
		var current models.CryptoDeposit
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("id = ?", d.ID).
			First(&current).Error; err != nil {
			return err
		}
		if current.Status == models.CryptoDepositCredited || current.KoboCredited > 0 {
			return nil // already done
		}

		// Payments row (provider-side evidence, same shape as a card deposit).
		payment := &models.Payment{
			UserID:     d.UserID,
			Provider:   "crypto-" + s.network(),
			Reference:  reference,
			AmountKobo: kobo,
			Currency:   "NGN",
			Status:     models.PaymentStatusSuccess,
			Channel:    models.PaymentChannelDeposit,
		}
		rawJSON := d.Raw
		if len(rawJSON) == 0 {
			rawJSON = datatypes.JSON([]byte("{}"))
		}
		payment.RawPayload = rawJSON
		if err := tx.Create(payment).Error; err != nil {
			// Unique reference collision (concurrent credit): treat as done.
			log.Warn("crypto: payment create conflict", "reference", reference, "error", err)
			return err
		}

		wallet, err := s.walletRepo.FindByUserIDForUpdate(ctx, d.UserID, tx)
		if err != nil {
			return err
		}
		before := wallet.MainBalance
		after := before + kobo
		if err := tx.Model(&models.Wallet{}).
			Where("id = ?", wallet.ID).
			Update("main_balance", after).Error; err != nil {
			return err
		}

		metadata, _ := json.Marshal(map[string]any{
			"tx_hash":      d.TxHash,
			"log_index":    d.LogIndex,
			"block_number": d.BlockNumber,
			"usdc_amount":  d.UsdcAmount,
			"test_mode":    true,
		})
		ledgerTxn := &models.WalletTransaction{
			WalletID:          wallet.ID,
			UserID:            d.UserID,
			Type:              "deposit",
			Amount:            kobo,
			BalanceBefore:     before,
			BalanceAfter:      after,
			Reference:         reference,
			ExternalReference: &d.TxHash,
			Description:       "Sepolia USDC test deposit",
			Status:            "completed",
			Metadata:          metadata,
		}
		if err := s.walletRepo.CreateTransaction(ctx, tx, ledgerTxn); err != nil {
			return err
		}

		// DR 1010 settlement clearing / CR 2010 user wallets — same transaction
		// as the balance change, so money and journal can never diverge.
		if err := s.ledger.Deposit(ctx, tx, d.UserID, ledgerTxn.ID, kobo, reference); err != nil {
			return err
		}

		// Mark the deposit credited.
		paymentID := payment.ID
		updates := map[string]any{
			"status":        models.CryptoDepositCredited,
			"kobo_credited": kobo,
			"payment_id":    paymentID,
			"confirmations": d.Confirmations,
		}
		if err := tx.Model(&models.CryptoDeposit{}).
			Where("id = ?", d.ID).
			Updates(updates).Error; err != nil {
			return err
		}

		log.Info("crypto: deposit credited",
			"id", d.ID, "user", d.UserID, "kobo", kobo, "reference", reference)
		return nil
	})
}

// ── Admin controls ─────────────────────────────────────────────────────────

func (s *cryptoService) Rescan(ctx context.Context) error {
	if !s.Enabled() {
		return ErrCryptoDisabled
	}
	network := s.network()
	// Rewind a couple of chunk sizes so a missed deposit is re-read without
	// rescanning the whole lookback window.
	if err := s.repo.RewindCursor(ctx, network, 4000); err != nil {
		// A missing cursor row is fine — ScanOnce treats "no cursor" as the
		// initial lookback.
		if !repositories.IsErrRecordNotFound(err) {
			return err
		}
	}
	return nil
}

// ── helpers ────────────────────────────────────────────────────────────────

func (s *cryptoService) markStatus(ctx context.Context, id uuid.UUID, status string, reason *string) error {
	updates := map[string]any{"status": status}
	if reason != nil {
		updates["reason"] = *reason
	}
	return s.db.WithContext(ctx).Model(&models.CryptoDeposit{}).
		Where("id = ?", id).
		Updates(updates).Error
}

func (s *cryptoService) updateConfirmations(ctx context.Context, id uuid.UUID, confs int) error {
	return s.db.WithContext(ctx).Model(&models.CryptoDeposit{}).
		Where("id = ?", id).
		Update("confirmations", confs).Error
}

func derefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func stringPtr(s string) *string { return &s }

func trim0xPrefix(s string) string { return strings.TrimPrefix(s, "0x") }
