package services

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/mannykings2/propvest-backend/internal/dto"
	"github.com/mannykings2/propvest-backend/internal/models"
	"github.com/mannykings2/propvest-backend/internal/repositories"
)

// Quote and Subscribe must answer with the same numbers: the price screen is
// only honest if the fee and the schedule it shows are the ones the transaction
// debits and stores. They share priceFor() and buildInstalmentSchedule(); this
// test runs both for every finish type and plan and compares the answers kobo by
// kobo, rather than checking each against an expectation that could drift on its
// own.
//
// The comparison goes through a real database (in-memory sqlite, pure Go), so
// the stored schedule is read back through the repository instead of being
// compared with the generator's own output.

// quoteLedger answers the fee questions the pricing path asks. Every other
// LedgerService method is unreachable here, so the embedded interface stays nil.
type quoteLedger struct {
	LedgerService
	rule models.FeeRule
}

func (l *quoteLedger) OffplanFeeKobo(_ context.Context, downKobo int64) (int64, error) {
	return feeFromRule(l.rule, downKobo), nil
}

func (l *quoteLedger) FeeRule(_ context.Context, _ string) (models.FeeRule, bool, error) {
	return l.rule, true, nil
}

func (l *quoteLedger) Investment(_ context.Context, _ *gorm.DB, _ uuid.UUID, _ *uuid.UUID, _ int64, _ string) error {
	return nil
}

func (l *quoteLedger) Post(_ context.Context, _ *gorm.DB, _ ...LedgerLine) (uuid.UUID, error) {
	return uuid.New(), nil
}

// quoteWalletRepo lends Subscribe a funded wallet without a row lock: locking is
// the wallet module's concern, not the pricing agreement this test proves.
type quoteWalletRepo struct {
	repositories.WalletRepository
	wallet models.Wallet
}

func (w *quoteWalletRepo) FindByUserIDForUpdate(_ context.Context, userID uuid.UUID, _ *gorm.DB) (*models.Wallet, error) {
	// A copy per call, so repeated Subscribe calls all start funded.
	wallet := w.wallet
	wallet.UserID = userID
	return &wallet, nil
}

func (w *quoteWalletRepo) CreateTransaction(_ context.Context, _ *gorm.DB, _ *models.WalletTransaction) error {
	return nil
}

func TestQuoteAndSubscribe_AgreeOnFeeAndSchedule(t *testing.T) {
	db := newOffplanPricingDB(t)
	ctx := context.Background()

	// Only the fields the pricing path reads are set; the rest of each row stays
	// empty, because a fixture that looks like a listing is not what is under
	// test here.
	projectID := uuid.New()
	finishes := []finishType{
		{ID: "carcass", Price: 45_000_000},
		{ID: "semi", Price: 52_000_000},
		{ID: "full", Price: 61_500_000},
	}
	finishJSON, err := json.Marshal(finishes)
	if err != nil {
		t.Fatalf("marshal finish types: %v", err)
	}
	project := models.OffplanProject{
		ID:          projectID,
		Name:        "Katampe Ridge",
		DownPct:     20,
		FinishTypes: datatypes.JSON(finishJSON),
	}
	if err := db.Create(&project).Error; err != nil {
		t.Fatalf("seed project: %v", err)
	}

	plans := []models.OffplanPlan{
		{PlanID: "3m", Months: 3},
		{PlanID: "6m", Months: 6},
		{PlanID: "12m", Months: 12},
	}
	for i := range plans {
		plans[i].ID = uuid.New()
		plans[i].ProjectID = projectID
		plans[i].IsActive = true
	}
	if err := db.Create(&plans).Error; err != nil {
		t.Fatalf("seed plans: %v", err)
	}

	// 2% of the down payment. The rate is read from this one rule by both
	// paths, which is the property the test is about.
	const rateBP = 200
	walletRepo := &quoteWalletRepo{wallet: models.Wallet{
		ID:          uuid.New(),
		MainBalance: 100_000_000_000, // ₦1bn: covers every combination here
	}}
	svc := NewOffplanService(
		repositories.NewOffplanRepository(db),
		walletRepo,
		db,
		&quoteLedger{rule: models.FeeRule{Code: models.FeeRuleOffplan, RateBP: rateBP}},
	)
	userID := uuid.New()

	for _, plan := range plans {
		for _, ft := range finishes {
			t.Run(plan.PlanID+"/"+ft.ID, func(t *testing.T) {
				quote, err := svc.Quote(ctx, projectID, ft.ID, plan.PlanID)
				if err != nil {
					t.Fatalf("quote: %v", err)
				}
				sub, err := svc.Subscribe(ctx, userID, projectID, dto.SubscribeOffplanRequest{
					PlanID:       plan.PlanID,
					FinishTypeID: ft.ID,
				})
				if err != nil {
					t.Fatalf("subscribe: %v", err)
				}

				// The fee the screen shows is the fee debited, and it is the
				// configured rate on the DOWN payment — not on the unit price.
				if sub.FeeKobo != quote.FeeKobo {
					t.Errorf("fee: subscribe debited %d kobo, quote showed %d", sub.FeeKobo, quote.FeeKobo)
				}
				if want := quote.DownPaymentKobo * rateBP / 10000; quote.FeeKobo != want {
					t.Errorf("fee: quote says %d kobo, %d bp of a %d kobo down payment is %d",
						quote.FeeKobo, rateBP, quote.DownPaymentKobo, want)
				}

				if sub.DownPaymentKobo != quote.DownPaymentKobo {
					t.Errorf("down payment: subscribe debited %d kobo, quote showed %d", sub.DownPaymentKobo, quote.DownPaymentKobo)
				}
				if sub.TotalDebitedKobo != quote.TotalDueTodayKobo {
					t.Errorf("due today: subscribe debited %d kobo, quote showed %d", sub.TotalDebitedKobo, quote.TotalDueTodayKobo)
				}
				if sub.BalanceKobo != quote.BalanceKobo {
					t.Errorf("balance: subscribe financed %d kobo, quote showed %d", sub.BalanceKobo, quote.BalanceKobo)
				}

				// The schedule the customer agreed to is the schedule stored.
				// Due dates are not compared: a quote taken today and a signature
				// after midnight legitimately land on different days. What must
				// not move is how many instalments there are and what each costs.
				if len(sub.Instalments) != len(quote.Schedule) {
					t.Fatalf("schedule: %d instalments stored, quote showed %d", len(sub.Instalments), len(quote.Schedule))
				}
				if len(quote.Schedule) != plan.Months {
					t.Errorf("schedule: quote showed %d rows for a %d-month plan", len(quote.Schedule), plan.Months)
				}
				var stored int64
				for i, row := range quote.Schedule {
					got := sub.Instalments[i]
					if got.Seq != row.Seq || got.AmountDueKobo != row.AmountKobo {
						t.Errorf("instalment %d: stored seq=%d amount=%d, quote showed seq=%d amount=%d",
							i+1, got.Seq, got.AmountDueKobo, row.Seq, row.AmountKobo)
					}
					stored += got.AmountDueKobo
				}
				if stored != quote.BalanceKobo {
					t.Errorf("schedule: stored instalments sum to %d kobo, balance is %d", stored, quote.BalanceKobo)
				}
			})
		}
	}
}

// newOffplanPricingDB gives each test its own in-memory database with the tables
// the subscribe transaction writes.
//
// The columns are declared here rather than AutoMigrated because the models
// carry Postgres-only DDL (uuid defaults, jsonb); what gorm needs is its column
// set, not the production schema.
func newOffplanPricingDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", uuid.NewString())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open in-memory database: %v", err)
	}

	tables := []string{
		`CREATE TABLE offplan_projects (
			id TEXT PRIMARY KEY, name TEXT, location TEXT, property_type TEXT,
			price_kobo INTEGER, stage TEXT, completion TEXT, developer TEXT,
			down_pct INTEGER, img TEXT, features TEXT, renders TEXT,
			finish_types TEXT, status TEXT,
			created_at DATETIME, updated_at DATETIME, deleted_at DATETIME)`,
		`CREATE TABLE offplan_plans (
			id TEXT PRIMARY KEY, project_id TEXT, plan_id TEXT, label TEXT,
			months INTEGER, grace_days INTEGER, rate_pct REAL, is_active NUMERIC,
			created_at DATETIME, updated_at DATETIME)`,
		`CREATE TABLE offplan_subscriptions (
			id TEXT PRIMARY KEY, user_id TEXT, project_id TEXT, plan_id TEXT,
			finish_type_id TEXT, price_kobo INTEGER, down_payment_kobo INTEGER,
			fee_kobo INTEGER, reference TEXT, status TEXT, terms_version INTEGER,
			terms_snapshot TEXT, created_at DATETIME, updated_at DATETIME)`,
		`CREATE TABLE offplan_instalments (
			id TEXT PRIMARY KEY, subscription_id TEXT, seq INTEGER, due_date DATE,
			amount_due_kobo INTEGER, amount_paid_kobo INTEGER, late_fee_kobo INTEGER,
			status TEXT, paid_at DATETIME, wallet_txn_id TEXT,
			created_at DATETIME, updated_at DATETIME)`,
		// Subscribe only writes the balance; the wallet itself is faked.
		`CREATE TABLE wallets (
			id TEXT PRIMARY KEY, main_balance INTEGER, updated_at DATETIME)`,
	}
	for _, ddl := range tables {
		if err := db.Exec(ddl).Error; err != nil {
			t.Fatalf("create test table: %v", err)
		}
	}
	return db
}
