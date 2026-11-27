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

	"github.com/mannykings2/propvest-backend/internal/dto"
	apperrors "github.com/mannykings2/propvest-backend/internal/errors"
	"github.com/mannykings2/propvest-backend/internal/logger"
	"github.com/mannykings2/propvest-backend/internal/models"
	"github.com/mannykings2/propvest-backend/internal/repositories"
)

// OffplanService implements the off-plan module (Phase 2, Workstream B).
//
// Endpoints backed by this service:
//   - ListProjects / GetProject: public read of seeded projects
//   - Subscribe: instalment purchase that debits the wallet in one locked
//     transaction (down payment + fee) and records the subscription
//
// P1 of docs/OFFPLAN_LIFECYCLE_PLAN.md is live here: Subscribe generates and
// stores the instalment schedule and freezes the disclosed terms on the
// subscription. Collecting an instalment (P2), the scheduler (P3) and
// cancellation (P4) are NOT built — no money moves after the down payment.
type OffplanService interface {
	// ListProjects returns active projects in the shape OffPlan.jsx renders.
	ListProjects(ctx context.Context) ([]dto.OffplanProjectResponse, error)
	// GetProject returns one project or ErrPropertyNotFound.
	GetProject(ctx context.Context, id uuid.UUID) (*dto.OffplanProjectResponse, error)
	// FeeDisclosure returns the subscription fee rule the product screen must
	// quote before a purchase.
	FeeDisclosure(ctx context.Context) (*dto.OffplanFeeResponse, error)
	// Quote returns what Subscribe would charge and schedule for one finish type
	// and plan, computed by the same code path.
	Quote(ctx context.Context, projectID uuid.UUID, finishTypeID, planID string) (*dto.OffplanQuoteResponse, error)
	// Subscribe debits the wallet (down payment plus the configured fee) and
	// creates a subscription record.
	Subscribe(ctx context.Context, userID, projectID uuid.UUID, req dto.SubscribeOffplanRequest) (*dto.OffplanSubscriptionResponse, error)
	// ListSubscriptions returns the user's subscriptions.
	ListSubscriptions(ctx context.Context, userID uuid.UUID) ([]dto.OffplanSubscriptionResponse, error)
}

type offplanService struct {
	offplanRepo repositories.OffplanRepository
	walletRepo  repositories.WalletRepository
	db          *gorm.DB
	ledger      LedgerService // Phase 7: balanced journal alongside the debit
}

// NewOffplanService constructs the service.
func NewOffplanService(
	offplanRepo repositories.OffplanRepository,
	walletRepo repositories.WalletRepository,
	db *gorm.DB,
	ledger LedgerService,
) OffplanService {
	return &offplanService{
		offplanRepo: offplanRepo,
		walletRepo:  walletRepo,
		db:          db,
		ledger:      ledger,
	}
}

// planJSON is one entry of the `plans` array OffPlan.jsx renders. It is built
// from offplan_plans, so the plan data the UI shows and the plan data the
// schedule is generated from are the same row.
type planJSON struct {
	ID     string  `json:"id"`
	Label  string  `json:"label"`
	Months int     `json:"months"`
	Rate   float64 `json:"rate"`
}

// plansResponse renders a project's plans in the frontend's shape.
func plansResponse(plans []models.OffplanPlan) (json.RawMessage, error) {
	entries := make([]planJSON, 0, len(plans))
	for _, p := range plans {
		entries = append(entries, planJSON{
			ID:     p.PlanID,
			Label:  p.Label,
			Months: p.Months,
			Rate:   p.RatePct,
		})
	}
	return json.Marshal(entries)
}

// offplanProjectToResponse maps the model to the frontend's render shape.
// finish_types/renders are Naira-denominated in the JSONB (matching the
// frontend constants); price_kobo is converted to Naira here for the top-level
// "price" field the UI shows.
func offplanProjectToResponse(p *models.OffplanProject, plans json.RawMessage) dto.OffplanProjectResponse {
	return dto.OffplanProjectResponse{
		ID:          p.ID,
		Name:        p.Name,
		Loc:         p.Location,
		Type:        p.PropertyType,
		Price:       p.PriceKobo / 100, // kobo → naira for display
		Stage:       p.Stage,
		Completion:  p.Completion,
		Developer:   p.Developer,
		DownPct:     p.DownPct,
		Img:         p.Img,
		Features:    json.RawMessage(p.Features),
		Renders:     json.RawMessage(p.Renders),
		FinishTypes: json.RawMessage(p.FinishTypes),
		Plans:       plans,
	}
}

func (s *offplanService) ListProjects(ctx context.Context) ([]dto.OffplanProjectResponse, error) {
	projects, err := s.offplanRepo.ListProjects(ctx)
	if err != nil {
		logger.FromContext(ctx).Error("failed to list off-plan projects", "error", err)
		return nil, apperrors.ErrInternalServer
	}

	// Every project's plans in one query, then hand each its own slice.
	byProject, err := s.offplanRepo.ListActivePlans(ctx)
	if err != nil {
		logger.FromContext(ctx).Error("failed to load off-plan plans", "error", err)
		return nil, apperrors.ErrInternalServer
	}

	out := make([]dto.OffplanProjectResponse, 0, len(projects))
	for i := range projects {
		plans, merr := plansResponse(byProject[projects[i].ID])
		if merr != nil {
			logger.FromContext(ctx).Error("failed to render off-plan plans", "error", merr)
			return nil, apperrors.ErrInternalServer
		}
		out = append(out, offplanProjectToResponse(&projects[i], plans))
	}
	return out, nil
}

func (s *offplanService) GetProject(ctx context.Context, id uuid.UUID) (*dto.OffplanProjectResponse, error) {
	p, err := s.offplanRepo.FindByID(ctx, id)
	if err != nil {
		if repositories.IsErrRecordNotFound(err) {
			return nil, apperrors.ErrPropertyNotFound
		}
		return nil, apperrors.ErrInternalServer
	}

	rows, err := s.offplanRepo.ListPlansByProject(ctx, id)
	if err != nil {
		logger.FromContext(ctx).Error("failed to load off-plan plans", "error", err, "project_id", id)
		return nil, apperrors.ErrInternalServer
	}
	plans, err := plansResponse(rows)
	if err != nil {
		logger.FromContext(ctx).Error("failed to render off-plan plans", "error", err, "project_id", id)
		return nil, apperrors.ErrInternalServer
	}

	resp := offplanProjectToResponse(p, plans)
	return &resp, nil
}

// offplanPricing is the server's own answer to "what will this cost", used by
// both the public quote and Subscribe. One code path means the amount on the
// price screen is the amount debited.
type offplanPricing struct {
	PriceKobo   int64
	DownKobo    int64
	FeeKobo     int64
	BalanceKobo int64
	Plan        models.OffplanPlan
}

// priceFor resolves the finish type's price, the project's down-payment
// requirement, the configured subscription fee and the plan. It is the only
// place those four numbers are combined.
func (s *offplanService) priceFor(ctx context.Context, project *models.OffplanProject, finishTypeID, planID string) (*offplanPricing, error) {
	priceKobo, err := resolveFinishTypePrice(json.RawMessage(project.FinishTypes), finishTypeID)
	if err != nil {
		return nil, err
	}

	// A plan id the project does not offer is rejected here: its existence is
	// the validation.
	plan, err := s.offplanRepo.FindPlan(ctx, project.ID, planID)
	if err != nil {
		if repositories.IsErrRecordNotFound(err) {
			return nil, apperrors.NewAppError("Invalid instalment plan", "invalid_plan")
		}
		logger.FromContext(ctx).Error("off-plan plan lookup failed",
			"error", err, "project_id", project.ID, "plan_id", planID)
		return nil, apperrors.ErrInternalServer
	}

	// Down payment = price × down_pct/100, the project's requirement. The fee is
	// the admin-configured rule on the DOWN PAYMENT (never the unit price), so
	// neither number is hard-coded here.
	downKobo := priceKobo * int64(project.DownPct) / 100
	feeKobo, err := s.ledger.OffplanFeeKobo(ctx, downKobo)
	if err != nil {
		logger.FromContext(ctx).Error("off-plan fee rule missing", "error", err)
		return nil, apperrors.ErrInternalServer
	}

	return &offplanPricing{
		PriceKobo:   priceKobo,
		DownKobo:    downKobo,
		FeeKobo:     feeKobo,
		BalanceKobo: priceKobo - downKobo,
		Plan:        *plan,
	}, nil
}

// Quote prices one finish type and plan and previews the schedule Subscribe
// would store. Public: a price must be readable before anyone signs in. The
// dates start today, so a quote is indicative until the customer signs.
func (s *offplanService) Quote(ctx context.Context, projectID uuid.UUID, finishTypeID, planID string) (*dto.OffplanQuoteResponse, error) {
	project, err := s.offplanRepo.FindByID(ctx, projectID)
	if err != nil {
		if repositories.IsErrRecordNotFound(err) {
			return nil, apperrors.ErrPropertyNotFound
		}
		logger.FromContext(ctx).Error("off-plan project lookup failed", "error", err, "project_id", projectID)
		return nil, apperrors.ErrInternalServer
	}

	pricing, err := s.priceFor(ctx, project, finishTypeID, planID)
	if err != nil {
		return nil, err
	}

	// The same generator Subscribe uses, so the split the screen shows is the
	// split that will be stored.
	schedule := buildInstalmentSchedule(pricing.BalanceKobo, pricing.Plan.Months, time.Now().UTC())
	rows := make([]dto.OffplanQuoteRow, 0, len(schedule))
	for _, r := range schedule {
		rows = append(rows, dto.OffplanQuoteRow{
			Seq:        r.Seq,
			DueDate:    r.DueDate.Format("2006-01-02"),
			AmountKobo: r.AmountKobo,
		})
	}

	resp := &dto.OffplanQuoteResponse{
		ProjectID:         project.ID,
		FinishTypeID:      finishTypeID,
		PlanID:            planID,
		Months:            pricing.Plan.Months,
		GraceDays:         pricing.Plan.GraceDays,
		PriceKobo:         pricing.PriceKobo,
		DownPct:           project.DownPct,
		DownPaymentKobo:   pricing.DownKobo,
		FeeKobo:           pricing.FeeKobo,
		TotalDueTodayKobo: pricing.DownKobo + pricing.FeeKobo,
		BalanceKobo:       pricing.BalanceKobo,
		Schedule:          rows,
	}
	if len(rows) > 0 {
		resp.FirstDueDate = rows[0].DueDate
		resp.LastDueDate = rows[len(rows)-1].DueDate
	}
	return resp, nil
}

// FeeDisclosure reads the off-plan subscription fee rule. There is no fallback
// number: an active rule is a precondition of Subscribe, so if it is missing the
// screen must say the fee is unavailable rather than quote a guess.
func (s *offplanService) FeeDisclosure(ctx context.Context) (*dto.OffplanFeeResponse, error) {
	rule, ok, err := s.ledger.FeeRule(ctx, models.FeeRuleOffplan)
	if err != nil {
		logger.FromContext(ctx).Error("off-plan fee rule unreadable", "error", err)
		return nil, apperrors.ErrInternalServer
	}
	if !ok {
		logger.FromContext(ctx).Error("off-plan fee rule missing")
		return nil, apperrors.ErrInternalServer
	}
	return &dto.OffplanFeeResponse{
		Code:    rule.Code,
		Name:    rule.Name,
		Basis:   rule.Basis,
		RateBP:  rule.RateBP,
		MinKobo: rule.MinKobo,
		CapKobo: rule.CapKobo,
	}, nil
}

// finishType is the decoded shape of one entry in the project's finish_types
// JSONB array (copied verbatim from the frontend constants, which are Naira).
type finishType struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Price int64  `json:"price"` // NAIRA
}

// Subscribe debits the wallet (down payment + the fee_rules subscription fee)
// and records the subscription atomically.
//
// FINANCIAL SAFETY (same rules as the investment module):
//   - Single DB transaction; wallet row locked with SELECT ... FOR UPDATE
//   - Amounts derived server-side from the project's finish type (never trust
//     the client's price)
//   - Exactly one ledger row for the debit
//   - Rejects with insufficient_funds when the main balance can't cover it
func (s *offplanService) Subscribe(ctx context.Context, userID, projectID uuid.UUID, req dto.SubscribeOffplanRequest) (*dto.OffplanSubscriptionResponse, error) {
	project, err := s.offplanRepo.FindByID(ctx, projectID)
	if err != nil {
		if repositories.IsErrRecordNotFound(err) {
			return nil, apperrors.ErrPropertyNotFound
		}
		return nil, apperrors.ErrInternalServer
	}

	// One pricing path for the quote and the charge: what the screen showed is
	// what this transaction debits, down to the kobo.
	pricing, perr := s.priceFor(ctx, project, req.FinishTypeID, req.PlanID)
	if perr != nil {
		return nil, perr
	}
	priceKobo, downKobo, feeKobo, plan := pricing.PriceKobo, pricing.DownKobo, pricing.FeeKobo, pricing.Plan
	// The snapshot records the rule that was actually applied, not the rate the
	// code expected: an admin edit must never rewrite a signed contract.
	feeRule, _, rerr := s.ledger.FeeRule(ctx, models.FeeRuleOffplan)
	if rerr != nil {
		logger.FromContext(ctx).Error("off-plan fee rule unreadable", "error", rerr)
		return nil, apperrors.ErrInternalServer
	}
	totalDebit := downKobo + feeKobo

	// P1: the payment schedule. Display only — nothing is collected yet, so
	// every row starts pending with amount_paid_kobo 0.
	balanceKobo := pricing.BalanceKobo
	subID := uuid.New()
	reference := "OSP-" + strings.ToUpper(uuid.NewString()[:12])
	now := time.Now().UTC()
	schedule := buildInstalmentSchedule(balanceKobo, plan.Months, now)
	instalments := make([]models.OffplanInstalment, 0, len(schedule))
	for _, row := range schedule {
		instalments = append(instalments, models.OffplanInstalment{
			ID:             uuid.New(),
			SubscriptionID: subID,
			Seq:            row.Seq,
			DueDate:        row.DueDate,
			AmountDueKobo:  row.AmountKobo,
			Status:         models.OffplanInstalmentPending,
		})
	}
	snapshot, merr := json.Marshal(offplanTerms{
		Version:     offplanTermsVersion,
		Currency:    "NGN",
		GeneratedAt: now,
		UnitPrice:   priceKobo,
		FinishType:  req.FinishTypeID,
		DownPct:     project.DownPct,
		Plan: offplanTermsPlan{
			PlanID:    plan.PlanID,
			Months:    plan.Months,
			GraceDays: plan.GraceDays,
			RatePct:   plan.RatePct,
		},
		DownPayment: downKobo,
		Fee: offplanTermsFee{
			Code:        feeRule.Code,
			Basis:       feeRule.Basis,
			RateBP:      feeRule.RateBP,
			MinKobo:     feeRule.MinKobo,
			CapKobo:     feeRule.CapKobo,
			ChargedKobo: feeKobo,
		},
		Balance:  balanceKobo,
		Schedule: scheduleTermsRows(schedule),
	})
	if merr != nil {
		logger.FromContext(ctx).Error("off-plan terms snapshot failed", "error", merr)
		return nil, apperrors.ErrInternalServer
	}

	var created *models.OffplanSubscription

	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		wallet, werr := s.walletRepo.FindByUserIDForUpdate(ctx, userID, tx)
		if werr != nil {
			if repositories.IsErrRecordNotFound(werr) {
				return apperrors.ErrWalletNotFound
			}
			return werr
		}

		if wallet.AvailableBalance() < totalDebit {
			return apperrors.NewAppError("Insufficient wallet balance to cover the down payment", "insufficient_funds")
		}

		before := wallet.MainBalance
		afterMain := before - totalDebit

		if uerr := tx.Model(&models.Wallet{}).
			Where("id = ?", wallet.ID).
			Update("main_balance", afterMain).Error; uerr != nil {
			return uerr
		}

		ledger := &models.WalletTransaction{
			WalletID:      wallet.ID,
			UserID:        userID,
			Type:          "investment",
			Amount:        totalDebit,
			BalanceBefore: before,
			BalanceAfter:  afterMain,
			Reference:     reference,
			Description:   fmt.Sprintf("Off-plan subscription: %s (%s finish, %s plan)", project.Name, req.FinishTypeID, req.PlanID),
			Status:        "completed",
		}
		if cerr := s.walletRepo.CreateTransaction(ctx, tx, ledger); cerr != nil {
			return cerr
		}

		// Phase 7: DR 2010 user wallet for the whole debit, then the split —
		// CR 2200 holdings (the down payment) and CR 3000 fee revenue (the
		// subscription fee from fee_rules, recorded like every fee).
		if lerr := s.ledger.Investment(ctx, tx, userID, &ledger.ID, downKobo, reference); lerr != nil {
			return lerr
		}
		if feeKobo > 0 {
			if _, lerr := s.ledger.Post(ctx, tx,
				LedgerLine{AccountCode: models.AccountFeeRevenueTransaction, Credit: feeKobo,
					Description: "Off-plan subscription fee", Ref: reference},
				LedgerLine{AccountCode: models.AccountUserWallets, UserID: &userID, WalletTxnID: &ledger.ID,
					Debit: feeKobo, Description: "Off-plan subscription fee", Ref: reference},
			); lerr != nil {
				return lerr
			}
		}

		sub := &models.OffplanSubscription{
			ID:              subID,
			UserID:          userID,
			ProjectID:       projectID,
			PlanID:          req.PlanID,
			FinishTypeID:    req.FinishTypeID,
			PriceKobo:       priceKobo,
			DownPaymentKobo: downKobo,
			FeeKobo:         feeKobo,
			Reference:       reference,
			Status:          models.OffplanSubActive,
			TermsVersion:    offplanTermsVersion,
			TermsSnapshot:   datatypes.JSON(snapshot),
		}
		if serr := s.offplanRepo.CreateSubscription(ctx, sub, tx); serr != nil {
			return serr
		}
		// Same transaction: a subscription never exists without the schedule it
		// was disclosed with.
		if ierr := s.offplanRepo.CreateInstalments(ctx, instalments, tx); ierr != nil {
			return ierr
		}

		created = sub
		return nil
	})

	if err != nil {
		switch {
		case errors.Is(err, apperrors.ErrWalletNotFound),
			errors.Is(err, apperrors.ErrPropertyNotFound),
			errors.Is(err, apperrors.ErrInvalidAmount):
			return nil, err
		}
		// Insufficient funds / invalid plan bubble up with their own message.
		var appErr *apperrors.AppError
		if errors.As(err, &appErr) {
			return nil, appErr
		}
		logger.FromContext(ctx).Error("off-plan subscribe failed", "user_id", userID, "error", err)
		return nil, apperrors.ErrInternalServer
	}

	logger.FromContext(ctx).Info("off-plan subscription created",
		"user_id", userID, "project_id", projectID, "reference", reference, "total_debit_kobo", totalDebit)

	return &dto.OffplanSubscriptionResponse{
		SubscriptionID:   created.ID,
		ProjectID:        projectID,
		ProjectName:      project.Name,
		Reference:        reference,
		PlanID:           req.PlanID,
		FinishTypeID:     req.FinishTypeID,
		PriceKobo:        priceKobo,
		DownPaymentKobo:  downKobo,
		FeeKobo:          feeKobo,
		TotalDebitedKobo: totalDebit,
		BalanceKobo:      balanceKobo,
		TermsVersion:     created.TermsVersion,
		Status:           created.Status,
		Instalments:      instalmentsToResponse(instalments),
		CreatedAt:        created.CreatedAt,
	}, nil
}

func (s *offplanService) ListSubscriptions(ctx context.Context, userID uuid.UUID) ([]dto.OffplanSubscriptionResponse, error) {
	subs, err := s.offplanRepo.ListSubscriptions(ctx, userID)
	if err != nil {
		logger.FromContext(ctx).Error("failed to list off-plan subscriptions", "error", err)
		return nil, apperrors.ErrInternalServer
	}

	// One query for every subscription's schedule rather than one per row.
	bySub, err := s.offplanRepo.ListInstalmentsByUser(ctx, userID)
	if err != nil {
		logger.FromContext(ctx).Error("failed to load off-plan schedules", "error", err)
		return nil, apperrors.ErrInternalServer
	}

	out := make([]dto.OffplanSubscriptionResponse, 0, len(subs))
	for _, sub := range subs {
		rows := bySub[sub.ID]
		out = append(out, dto.OffplanSubscriptionResponse{
			SubscriptionID:   sub.ID,
			ProjectID:        sub.ProjectID,
			ProjectName:      sub.ProjectName,
			Reference:        sub.Reference,
			PlanID:           sub.PlanID,
			FinishTypeID:     sub.FinishTypeID,
			PriceKobo:        sub.PriceKobo,
			DownPaymentKobo:  sub.DownPaymentKobo,
			FeeKobo:          sub.FeeKobo,
			TotalDebitedKobo: sub.DownPaymentKobo + sub.FeeKobo,
			BalanceKobo:      sub.PriceKobo - sub.DownPaymentKobo,
			TermsVersion:     sub.TermsVersion,
			Status:           sub.Status,
			Instalments:      instalmentsToResponse(rows),
			CreatedAt:        sub.CreatedAt,
		})
	}
	return out, nil
}

// resolveFinishTypePrice finds the finish type by id and returns its price in
// KOBO (the JSONB stores Naira, so ×100). Returns ErrInvalidAmount when the id
// doesn't match any entry.
func resolveFinishTypePrice(raw json.RawMessage, finishTypeID string) (int64, error) {
	var types []finishType
	if err := json.Unmarshal(raw, &types); err != nil {
		return 0, apperrors.ErrInternalServer
	}
	for _, ft := range types {
		if ft.ID == finishTypeID {
			if ft.Price <= 0 {
				return 0, apperrors.ErrInvalidAmount
			}
			return ft.Price * 100, nil
		}
	}
	return 0, apperrors.NewAppError("Invalid finish type", "invalid_finish_type")
}

// ── Schedule and terms snapshot (P1) ───────────────────────────────────────

// offplanTermsVersion identifies the disclosure format stored on a
// subscription. Bump it when the snapshot's meaning changes, never its values.
const offplanTermsVersion = 1

// scheduleRow is one computed instalment before it becomes a database row.
type scheduleRow struct {
	Seq        int
	DueDate    time.Time
	AmountKobo int64
}

// buildInstalmentSchedule splits balanceKobo into `months` monthly instalments
// starting one month after start.
//
// The split is exact: base = balance/months, and the remainder (always less
// than months, in kobo) is added one kobo at a time to the earliest rows. So
// sum(rows) == balanceKobo for every input, and no instalment differs from
// another by more than one kobo — which is what a statement needs to balance.
//
// A row worth 0 kobo is skipped rather than scheduled: a due date for ₦0 is not
// a payment and would show up as a demand for nothing. That only happens when
// the balance has fewer kobo than the plan has months, which real unit prices
// never do, but the invariant should not depend on the price being large.
func buildInstalmentSchedule(balanceKobo int64, months int, start time.Time) []scheduleRow {
	if months <= 0 || balanceKobo <= 0 {
		return nil
	}
	base := balanceKobo / int64(months)
	remainder := balanceKobo % int64(months)

	rows := make([]scheduleRow, 0, months)
	for i := 1; i <= months; i++ {
		amount := base
		if int64(i) <= remainder {
			amount++
		}
		if amount <= 0 {
			continue
		}
		rows = append(rows, scheduleRow{
			Seq:        len(rows) + 1,
			DueDate:    addMonthsClamped(start, i),
			AmountKobo: amount,
		})
	}
	return rows
}

// addMonthsClamped adds n calendar months to t and keeps the day of month,
// clamped to the last day of the target month (31 Jan + 1 month = 28/29 Feb).
// Without the clamp, Go normalises 31 Jan + 1 month into early March, which
// would silently move a due date into the following month.
func addMonthsClamped(t time.Time, n int) time.Time {
	y, m, d := t.Date()
	first := time.Date(y, m, 1, 0, 0, 0, 0, time.UTC).AddDate(0, n, 0)
	lastDay := time.Date(first.Year(), first.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
	if d > lastDay {
		d = lastDay
	}
	return time.Date(first.Year(), first.Month(), d, 0, 0, 0, 0, time.UTC)
}

// offplanTerms is the disclosure frozen on the subscription at signature. It
// is stored once and never rewritten: every later fee-rule edit applies to new
// subscriptions only.
type offplanTerms struct {
	Version     int               `json:"version"`
	Currency    string            `json:"currency"`
	GeneratedAt time.Time         `json:"generated_at"`
	UnitPrice   int64             `json:"unit_price_kobo"`
	FinishType  string            `json:"finish_type_id"`
	DownPct     int               `json:"down_pct"`
	Plan        offplanTermsPlan  `json:"plan"`
	DownPayment int64             `json:"down_payment_kobo"`
	Fee         offplanTermsFee   `json:"fee"`
	Balance     int64             `json:"balance_kobo"`
	Schedule    []offplanTermsRow `json:"schedule"`
}

type offplanTermsPlan struct {
	PlanID    string  `json:"plan_id"`
	Months    int     `json:"months"`
	GraceDays int     `json:"grace_days"`
	RatePct   float64 `json:"rate_pct"`
}

// offplanTermsFee records the exact fee rule row that produced the charge, so a
// dispute can be answered from the contract rather than from today's settings.
type offplanTermsFee struct {
	Code        string `json:"code"`
	Basis       string `json:"basis"`
	RateBP      int    `json:"rate_bp"`
	MinKobo     int64  `json:"min_kobo"`
	CapKobo     *int64 `json:"cap_kobo"`
	ChargedKobo int64  `json:"charged_kobo"`
}

type offplanTermsRow struct {
	Seq        int    `json:"seq"`
	DueDate    string `json:"due_date"`
	AmountKobo int64  `json:"amount_kobo"`
}

func scheduleTermsRows(rows []scheduleRow) []offplanTermsRow {
	out := make([]offplanTermsRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, offplanTermsRow{
			Seq:        r.Seq,
			DueDate:    r.DueDate.Format("2006-01-02"),
			AmountKobo: r.AmountKobo,
		})
	}
	return out
}

// instalmentsToResponse maps stored rows (or freshly generated ones) to the
// wire shape. Due dates are calendar days, so they are strings, not timestamps.
func instalmentsToResponse(rows []models.OffplanInstalment) []dto.OffplanInstalmentResponse {
	out := make([]dto.OffplanInstalmentResponse, 0, len(rows))
	for _, r := range rows {
		out = append(out, dto.OffplanInstalmentResponse{
			Seq:            r.Seq,
			DueDate:        r.DueDate.Format("2006-01-02"),
			AmountDueKobo:  r.AmountDueKobo,
			AmountPaidKobo: r.AmountPaidKobo,
			LateFeeKobo:    r.LateFeeKobo,
			Status:         r.Status,
		})
	}
	return out
}
