# Verify Bugs Are Working

Quick tests to confirm each bug actually exists and is demonstrable.

---

## ✅ BUG A1: Payment Idempotency Race

### Quick Test

**Bruno request** (`duplicate-payment-test.bru`):
```
POST http://localhost:8080/api/v1/webhooks/paystack
Content-Type: application/json

{
  "event": "charge.success",
  "data": {
    "reference": "PAY-TEST-001",
    "amount": 5000000,
    "customer": {
      "email": "test@example.com"
    }
  }
}
```

**How to test**:
1. Send the request
2. **Immediately** send it again (within 100ms)
3. Check database:

```sql
SELECT COUNT(*) as credits, SUM(amount) as total_amount
FROM wallet_transactions  
WHERE reference = 'PAY-TEST-001';
```

**Expected with bug**: `credits = 2`, `total_amount = 10000000` (double credit!)  
**Expected after fix**: `credits = 1`, `total_amount = 5000000`

---

## ✅ BUG A2: Earnings Transfer Negative Balance

### Quick Test

**Setup**:
```sql
-- Give user exactly 100,000 kobo in earnings
UPDATE wallets 
SET earnings_balance = 100000  
WHERE user_id = '<your-test-user-id>';
```

**Bruno request** (`transfer-earnings-race.bru`):
```
POST http://localhost:8080/api/v1/wallet/transfer-earnings
Authorization: Bearer <token>
Content-Type: application/json

{
  "amount_kobo": 100000
}
```

**How to test**:
1. Send the request
2. **Immediately** send it again
3. Check database:

```sql
SELECT earnings_balance, main_balance
FROM wallets
WHERE user_id = '<your-test-user-id>';
```

**Expected with bug**: `earnings_balance < 0` (negative! maybe -100,000)  
**Expected after fix**: `earnings_balance = 0`, second request returns "insufficient earnings" error

---

## ✅ BUG D2: Minimum Withdrawal Validation

### Quick Test

**Bruno request** (`tiny-withdrawal.bru`):
```
POST http://localhost:8080/api/v1/wallet/withdraw
Authorization: Bearer <token>
Content-Type: application/json

{
  "amount_kobo": 100,
  "bank_code": "044",
  "account_number": "0123456789"
}
```

**How to test**:
1. Send request for 100 kobo (₦1)
2. Check response

**Expected with bug**: 
- Status: 200 OK or 201 Created
- Withdrawal created for ₦1

**Expected after fix**:
- Status: 400 Bad Request  
- Error: "Amount below minimum withdrawal of ₦100"

---

## 🔍 Automated Verification Script

Save this as `verify_bugs.sql` and run in DataGrip:

```sql
-- Verify Bug A1: Check for duplicate payment credits
SELECT 
    'BUG A1 CHECK' as test,
    reference,
    COUNT(*) as credit_count,
    CASE 
        WHEN COUNT(*) > 1 THEN '❌ BUG EXISTS - Duplicates found!'
        ELSE '✅ Fixed - No duplicates'
    END as status
FROM wallet_transactions
WHERE reference LIKE 'PAY-TEST-%'
GROUP BY reference
HAVING COUNT(*) > 1;

-- Verify Bug A2: Check for negative earnings
SELECT
    'BUG A2 CHECK' as test,
    user_id,
    earnings_balance,
    CASE
        WHEN earnings_balance < 0 THEN '❌ BUG EXISTS - Negative balance!'
        ELSE '✅ Fixed - No negative balances'
    END as status
FROM wallets
WHERE earnings_balance < 0;

-- Verify Bug D2: Check for tiny withdrawals
SELECT
    'BUG D2 CHECK' as test,
    id,
    amount,
    status,
    CASE
        WHEN amount < 10000 THEN '❌ BUG EXISTS - Withdrawal below minimum!'
        ELSE '✅ Fixed - All withdrawals above minimum'
    END as status
FROM wallet_transactions
WHERE type = 'withdrawal'
  AND amount < 10000
ORDER BY created_at DESC
LIMIT 5;
```

---

## 🎬 Before Recording Checklist

For each task, verify:

- [ ] Bug exists (run quick test above)
- [ ] Symptoms are visible (duplicate rows, negative balance, etc.)
- [ ] You can reproduce it consistently
- [ ] Database shows the problem clearly
- [ ] You know the exact line to fix
- [ ] You understand WHY the bug happens

If all checked → **Ready to record!**

---

## 🆘 If Bugs Don't Work

### Bug A1 not creating duplicates?
- Make sure requests are truly concurrent (<100ms apart)
- Try using a script to send 10 requests simultaneously
- Check server logs for any errors

### Bug A2 not going negative?
- Ensure you're using `FindByUserID` not `FindByUserIDForUpdate`
- Check the transaction is actually removed from the method
- Try with 3+ concurrent requests

### Bug D2 still rejecting small amounts?
- Verify the check is actually commented out
- Rebuild the binary: `go build ./cmd/api`
- Restart the server

---

## Next: Get Recording Script

Once verified, tell me:
> **"give me the script for Task A1"**

