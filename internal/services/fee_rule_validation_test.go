package services

import (
	"errors"
	"testing"

	"github.com/mannykings2/propvest-backend/internal/models"
)

// A cap is a promise. With bad data already in the table (a floor above the
// cap) the customer pays the cap, never the floor — the validator refuses to
// create such a rule, so this guards rows that predate validation.
func TestFeeFromRule_CapBeatsFloor(t *testing.T) {
	rule := modelsFeeWithdrawal()
	rule.MinKobo = 900000 // ₦9,000 floor
	cap := int64(500000)  // ₦5,000 cap
	rule.CapKobo = &cap

	if fee := feeFromRule(rule, 10000000); fee != cap {
		t.Fatalf("fee = %d kobo, want the cap %d", fee, cap)
	}
}

// A flat fee is a rule with rate_bp 0 and a floor; the old "zero rate means
// zero fee" shortcut silently dropped it.
func TestFeeFromRule_FlatFee(t *testing.T) {
	rule := modelsFeeOffplan()
	rule.RateBP = 0
	rule.MinKobo = 250000 // ₦2,500

	if fee := feeFromRule(rule, 50000000); fee != 250000 {
		t.Fatalf("flat fee = %d kobo, want 250000", fee)
	}
}

// Validation runs on the rule as it will be STORED. The dangerous edit is a
// lone min_kobo in the request: per-field checks pass it, and a ₦100 withdrawal
// is then charged the floor.
func TestValidateFeeRule_RefusesDangerousMergedState(t *testing.T) {
	withdrawal := modelsFeeWithdrawal()

	floorAboveCap := withdrawal
	cap := int64(500000)
	floorAboveCap.CapKobo = &cap
	floorAboveCap.MinKobo = 2000000 // ₦20,000 floor over a ₦5,000 cap

	overCeiling := withdrawal
	overCeiling.RateBP = 1001 // 10.01% is past the transaction ceiling

	negative := withdrawal
	negative.RateBP = -1

	flatNoCap := withdrawal // a floor with no cap is legitimate
	flatNoCap.RateBP = 0
	flatNoCap.MinKobo = 250000

	cases := map[string]struct {
		rule    models.FeeRule
		wantErr bool
	}{
		"floor above cap is refused":               {floorAboveCap, true},
		"rate above the 10% ceiling is refused":    {overCeiling, true},
		"negative rate is refused":                 {negative, true},
		"flat fee with no cap is allowed":          {flatNoCap, false},
		"the shipped withdrawal defaults are fine": {withdrawal, false},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			err := validateFeeRule(tc.rule)
			switch {
			case tc.wantErr && err == nil:
				t.Fatal("expected a rejection, got nil")
			case !tc.wantErr && err != nil:
				t.Fatalf("unexpected rejection: %v", err)
			case tc.wantErr && !errors.Is(err, ErrFeeRuleRejected):
				// The handler branches on this sentinel to answer 422 instead
				// of 500, so an unwrapped rejection would surface as a server
				// fault and hide the reason from the admin.
				t.Fatalf("rejection must wrap ErrFeeRuleRejected: %v", err)
			}
		})
	}
}
