// Command seed creates local development accounts so every role in the app can
// be exercised without going through registration (which needs email/SMS
// verification and an admin to promote the role).
//
//	go run ./cmd/seed
//
// It is IDEMPOTENT: each account is found by email and updated in place, so
// re-running after a password change or a role edit restores the documented
// credentials instead of failing on the unique indexes. The ledger credit is
// guarded by a fixed reference, so a rerun never double-funds the wallet.
//
// It also applies pending migrations, because the API does that on boot anyway
// and a seed against a half-migrated schema would fail on missing tables.
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/google/uuid"
	"github.com/mannykings2/propvest-backend/internal/config"
	"github.com/mannykings2/propvest-backend/internal/database"
	"github.com/mannykings2/propvest-backend/internal/models"
	"github.com/mannykings2/propvest-backend/internal/services"
	"github.com/mannykings2/propvest-backend/internal/utils/password"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// seedPassword satisfies the registration policy (12+ chars, upper, lower,
// digit, special). Local development only — never use it anywhere real.
const seedPassword = "PropVest@2026"

// seedAccount describes one demo login.
type seedAccount struct {
	Email        string
	Phone        string
	FullName     string
	Role         string
	KYCStatus    string
	FundKobo     int64 // main-balance credit, 0 = leave unfunded
	CreditRef    string
	Organization string // non-empty => also create a verified developer row
}

var accounts = []seedAccount{
	{
		Email:     "investor@propvest.test",
		Phone:     "+2349000000001",
		FullName:  "Ada Investor",
		Role:      models.RoleInvestor,
		KYCStatus: "approved",
		FundKobo:  50_000_000, // ₦500,000
		CreditRef: "SEED-CREDIT-INVESTOR-001",
	},
	{
		Email:     "admin@propvest.test",
		Phone:     "+2349000000002",
		FullName:  "Bode Admin",
		Role:      models.RoleAdmin,
		KYCStatus: "approved",
	},
	{
		Email:        "developer@propvest.test",
		Phone:        "+2349000000003",
		FullName:     "Chika Developer",
		Role:         models.RoleDeveloper,
		KYCStatus:    "approved",
		Organization: "PropVest Partner Holdings",
	},
}

func main() {
	cfg := config.Load()
	if err := cfg.Validate(); err != nil {
		log.Fatalf("invalid configuration: %v", err)
	}

	database.Connect(cfg)
	if err := database.RunMigrations(cfg.DatabaseURL); err != nil {
		log.Fatalf("migrations failed: %v", err)
	}

	ctx := context.Background()
	ledger := services.NewLedgerService(database.DB)
	// The chart must exist before any journal posts, and the fee rules are what
	// withdrawals and the pricing screens read.
	if err := ledger.EnsureChartOfAccounts(ctx); err != nil {
		log.Fatalf("seed chart of accounts: %v", err)
	}
	if err := services.EnsureFeeRules(ctx, database.DB); err != nil {
		log.Fatalf("seed fee rules: %v", err)
	}

	hash, err := password.HashWithCost(seedPassword, cfg.BcryptCost)
	if err != nil {
		log.Fatalf("hash password: %v", err)
	}

	seeded := make(map[string]*models.User, len(accounts))
	for i := range accounts {
		acct := accounts[i]
		user, err := upsertUser(acct, hash)
		if err != nil {
			log.Fatalf("seed %s: %v", acct.Email, err)
		}
		seeded[acct.Email] = user
		if acct.FundKobo > 0 {
			if err := creditOnce(ctx, ledger, user, acct.FundKobo, acct.CreditRef); err != nil {
				log.Fatalf("fund %s: %v", acct.Email, err)
			}
		}
		fmt.Printf("✓ %-26s %-11s %s\n", acct.Email, acct.Role, user.ID)
	}

	// Developers exist only after the admin row so verified_by has a real actor.
	admin := seeded["admin@propvest.test"]
	for i := range accounts {
		acct := accounts[i]
		if acct.Organization == "" {
			continue
		}
		if err := upsertDeveloper(seeded[acct.Email], acct, admin.ID); err != nil {
			log.Fatalf("seed developer %s: %v", acct.Email, err)
		}
		fmt.Printf("✓ developer %q verified for %s\n", acct.Organization, acct.Email)
	}

	fmt.Println()
	fmt.Println("Seed complete. Log in with the SAME password for all three:")
	fmt.Printf("  password: %s\n\n", seedPassword)
	for _, a := range accounts {
		var w models.Wallet
		if err := database.DB.Where("user_id = ?", seeded[a.Email].ID).First(&w).Error; err != nil {
			log.Fatalf("read wallet for %s: %v", a.Email, err)
		}
		fmt.Printf("  %-26s %-10s balance ₦%s\n", a.Email, a.Role, naira(w.MainBalance))
	}
}

// upsertUser finds the account by email and brings it back to the documented
// shape, or creates it with a wallet. Every role needs a wallet: the wallet
// service, dashboard and withdrawal flow all assume one exists.
func upsertUser(acct seedAccount, hash string) (*models.User, error) {
	var user models.User
	err := database.DB.Where("email = ?", acct.Email).First(&user).Error
	switch {
	case err == nil:
		updates := map[string]any{
			"password_hash":  hash,
			"full_name":      acct.FullName,
			"role":           acct.Role,
			"kyc_status":     acct.KYCStatus,
			"is_active":      true,
			"email_verified": true,
			"suspended_at":   nil,
			"suspended_by":   nil,
		}
		if err := database.DB.Model(&user).Updates(updates).Error; err != nil {
			return nil, err
		}
		if err := database.DB.First(&user, "id = ?", user.ID).Error; err != nil {
			return nil, err
		}
	case isNotFound(err):
		user = models.User{
			ID:            uuid.New(),
			Email:         acct.Email,
			Phone:         acct.Phone,
			FullName:      acct.FullName,
			PasswordHash:  hash,
			Role:          acct.Role,
			KYCStatus:     acct.KYCStatus,
			IsActive:      true,
			EmailVerified: true,
		}
		if err := database.DB.Create(&user).Error; err != nil {
			return nil, fmt.Errorf("create user (is phone %s free?): %w", acct.Phone, err)
		}
	default:
		return nil, err
	}

	var wallet models.Wallet
	werr := database.DB.Where("user_id = ?", user.ID).First(&wallet).Error
	if isNotFound(werr) {
		wallet = models.Wallet{ID: uuid.New(), UserID: user.ID, Currency: "NGN"}
		if err := database.DB.Create(&wallet).Error; err != nil {
			return nil, err
		}
	} else if werr != nil {
		return nil, werr
	}
	return &user, nil
}

// creditOnce posts one balanced ledger journal + wallet transaction the first
// time it runs. The reference is the idempotency anchor: a second run finds the
// row and does nothing, so the balance cannot inflate on every seed.
func creditOnce(ctx context.Context, ledger services.LedgerService, user *models.User, amount int64, ref string) error {
	return database.DB.Transaction(func(tx *gorm.DB) error {
		var wallet models.Wallet
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("user_id = ?", user.ID).First(&wallet).Error; err != nil {
			return err
		}

		var existing int64
		if err := tx.Model(&models.WalletTransaction{}).
			Where("reference = ?", ref).Count(&existing).Error; err != nil {
			return err
		}
		if existing > 0 {
			return nil // already funded by an earlier seed run
		}

		before := wallet.MainBalance
		txn := &models.WalletTransaction{
			ID:            uuid.New(),
			WalletID:      wallet.ID,
			UserID:        user.ID,
			Type:          "deposit",
			Amount:        amount,
			BalanceBefore: before,
			BalanceAfter:  before + amount,
			Reference:     ref,
			Description:   "Seed credit for local testing",
			Status:        "completed",
		}
		if err := tx.Create(txn).Error; err != nil {
			return err
		}
		if err := ledger.Deposit(ctx, tx, user.ID, txn.ID, amount, ref); err != nil {
			return err
		}
		return tx.Model(&models.Wallet{}).Where("id = ?", wallet.ID).
			Update("main_balance", gorm.Expr("main_balance + ?", amount)).Error
	})
}

// upsertDeveloper gives the developer account a VERIFIED organisation, which is
// what gates listing submission (a pending row would leave the portal read-only).
func upsertDeveloper(user *models.User, acct seedAccount, verifiedBy uuid.UUID) error {
	var dev models.Developer
	err := database.DB.Where("user_id = ?", user.ID).First(&dev).Error
	switch {
	case err == nil:
		now := time.Now()
		return database.DB.Model(&dev).Updates(map[string]any{
			"organization_name":   acct.Organization,
			"contact_email":       acct.Email,
			"contact_phone":       acct.Phone,
			"verification_status": models.DeveloperVerificationVerified,
			"verified_at":         now,
			"verified_by":         verifiedBy,
		}).Error
	case isNotFound(err):
		now := time.Now()
		dev = models.Developer{
			ID:                 uuid.New(),
			UserID:             user.ID,
			OrganizationName:   acct.Organization,
			RegistrationNumber: ptr("RC-1234567"),
			ContactEmail:       acct.Email,
			ContactPhone:       ptr(acct.Phone),
			Country:            "Nigeria",
			VerificationStatus: models.DeveloperVerificationVerified,
			VerifiedAt:         &now,
			VerifiedBy:         &verifiedBy,
		}
		return database.DB.Create(&dev).Error
	default:
		return err
	}
}

func isNotFound(err error) bool {
	return err == gorm.ErrRecordNotFound
}

func ptr[T any](v T) *T { return &v }

// naira renders kobo as a grouped naira amount for the summary printout.
func naira(kobo int64) string {
	whole := kobo / 100
	cents := kobo % 100
	digits := fmt.Sprintf("%d", whole)
	out := make([]byte, 0, len(digits)+len(digits)/3)
	for i, d := range []byte(digits) {
		if i > 0 && (len(digits)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, d)
	}
	return fmt.Sprintf("%s.%02d", out, cents)
}
