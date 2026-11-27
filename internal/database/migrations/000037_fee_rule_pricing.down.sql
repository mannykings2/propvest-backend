DELETE FROM fee_rules WHERE code = 'offplan_subscription_fee';

UPDATE fee_rules
SET rate_bp = 100,
    cap_kobo = 200000,
    updated_at = NOW()
WHERE code = 'withdrawal_transaction_fee'
  AND rate_bp = 50
  AND cap_kobo = 500000;
