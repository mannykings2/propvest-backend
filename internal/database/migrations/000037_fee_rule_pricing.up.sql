-- ── Fee rule pricing: 0.5% / ₦5,000 withdrawal, off-plan fee as a rule ─────
--
-- The fee engine already reads fee_rules, so pricing is data, not code. This
-- migration moves the withdrawal fee from the legacy 1.0% / ₦2,000 values and
-- adds the off-plan subscription fee (previously hard-coded at 2% in
-- offplan_service.go).
--
-- The withdrawal update is conditional on the legacy defaults: a database
-- where an admin already set a different rate keeps the admin's number.

UPDATE fee_rules
SET rate_bp = 50,          -- 0.5%
    cap_kobo = 500000,     -- ₦5,000
    updated_at = NOW()
WHERE code = 'withdrawal_transaction_fee'
  AND rate_bp = 100
  AND cap_kobo = 200000;

INSERT INTO fee_rules (code, name, fee_type, basis, rate_bp, min_kobo)
VALUES ('offplan_subscription_fee', 'Off-plan subscription fee', 'transaction',
        'offplan_down_payment', 200, 0)
ON CONFLICT (code) DO NOTHING;
