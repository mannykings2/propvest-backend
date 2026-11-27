package services

import (
	"testing"

	"github.com/mannykings2/propvest-backend/internal/models"
)

// The fee maths is the part of the Money layer a user can feel, so it is
// pinned against the worked examples from the plan (Phase 7, fee model):
//
//	withdrawal fee:         0.5% capped at ₦5,000
//	off-plan subscription:  2% of the down payment
//	performance fee:        10–15% of distributed profit, never principal
func TestWithdrawalFee_WorksExamples(t *testing.T) {
	rule := modelsFeeWithdrawal()

	cases := []struct {
		name       string
		amountKobo int64
		wantFee    int64
		wantNet    int64
	}{
		{"₦1,000 withdrawal → ₦5 fee", 100000, 500, 99500},
		{"₦500,000 withdrawal → ₦2,500 fee (below the cap)", 50000000, 250000, 49750000},
		{"₦2,000,000 withdrawal → cap binds at exactly ₦5,000", 200000000, 500000, 199500000},
		{"tiny withdrawal: 0.5%% of 50 kobo rounds down to nothing (integer maths never rounds up against the user)", 50, 0, 50},
		{"zero withdrawal charges nothing", 0, 0, 0},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fee := feeFromRule(rule, tc.amountKobo)
			if fee != tc.wantFee {
				t.Fatalf("fee = %d kobo, want %d", fee, tc.wantFee)
			}
			if net := tc.amountKobo - fee; net != tc.wantNet {
				t.Fatalf("net = %d kobo, want %d", net, tc.wantNet)
			}
		})
	}
}

// The off-plan fee is pricing, not code: the same 2%/rate-from-fee_rules maths
// the subscription path now calls instead of its old hard-coded `× 2 / 100`.
func TestOffplanFee_WorksExample(t *testing.T) {
	rule := modelsFeeOffplan()
	const down = int64(100000000) // ₦1,000,000 down payment
	if fee := feeFromRule(rule, down); fee != 2000000 {
		t.Fatalf("2%% of ₦1,000,000 = %d kobo, want 2000000 (₦20,000)", fee)
	}
}

// The seeded defaults are the numbers the product advertises and migration
// 000037 writes: 0.5% / ₦5,000 withdrawal and 2% off-plan.
func TestFeeRuleSeeds_Defaults(t *testing.T) {
	var withdrawal, offplan *models.FeeRule
	for i := range feeRuleSeeds {
		switch feeRuleSeeds[i].Code {
		case models.FeeRuleWithdrawal:
			withdrawal = &feeRuleSeeds[i]
		case models.FeeRuleOffplan:
			offplan = &feeRuleSeeds[i]
		}
	}
	if withdrawal == nil {
		t.Fatal("withdrawal rule missing from the seeds")
	}
	if withdrawal.RateBP != 50 {
		t.Fatalf("withdrawal rate = %d bp, want 50 (0.5%%)", withdrawal.RateBP)
	}
	if withdrawal.CapKobo == nil || *withdrawal.CapKobo != 500000 {
		t.Fatalf("withdrawal cap = %v kobo, want 500000 (₦5,000)", withdrawal.CapKobo)
	}
	if offplan == nil {
		t.Fatal("off-plan rule missing from the seeds")
	}
	if offplan.RateBP != 200 {
		t.Fatalf("off-plan rate = %d bp, want 200 (2%%)", offplan.RateBP)
	}
}

func TestPerformanceFee_DistributedProfitOnly(t *testing.T) {
	rule := modelsFeePerformance(1250) // 12.5%, the mid-band default

	const gross = int64(10000) // ₦100 gross distribution
	fee := feeFromRule(rule, gross)
	if fee != 1250 {
		t.Fatalf("fee at 12.5%% of ₦100 = %d kobo, want 1250 (₦12.50)", fee)
	}
	if net := gross - fee; net != 8750 {
		t.Fatalf("investor share = %d kobo, want 8750 (₦87.50)", net)
	}

	// The band endpoints must both be legal and charge only the profit.
	for _, bp := range []int{1000, 1500} {
		f := feeFromRule(modelsFeePerformance(bp), gross)
		want := gross * int64(bp) / 10000
		if f != want {
			t.Fatalf("rate %d bp: fee = %d, want %d", bp, f, want)
		}
	}

	// No distribution, no fee — the engine never touches principal.
	if f := feeFromRule(rule, 0); f != 0 {
		t.Fatalf("zero gross must charge nothing, got %d", f)
	}
}

// A fee can never exceed the amount it was charged on, whatever the rules say.
func TestFeeFromRule_CappedAtBasis(t *testing.T) {
	greedy := modelsFeeWithdrawal()
	greedy.RateBP = 20000 // 200% — would take more than the withdrawal itself
	if f := feeFromRule(greedy, 1000); f != 1000 {
		t.Fatalf("fee must be capped at the basis, got %d", f)
	}
}

// helpers: the seeded rule shapes, without needing a database.
func modelsFeeWithdrawal() models.FeeRule {
	return models.FeeRule{Code: models.FeeRuleWithdrawal, FeeType: "transaction", Basis: "withdrawal", RateBP: 50, CapKobo: int64Ptr(500000)}
}

func modelsFeeOffplan() models.FeeRule {
	return models.FeeRule{Code: models.FeeRuleOffplan, FeeType: "transaction", Basis: "offplan_down_payment", RateBP: 200}
}

func modelsFeePerformance(rateBP int) models.FeeRule {
	return models.FeeRule{Code: models.FeeRulePerformanceDefault, FeeType: "performance", Basis: "distributed_profit", RateBP: rateBP}
}
