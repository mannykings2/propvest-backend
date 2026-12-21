# How to Apply the Fix (For Video Recording)

## The Fix: Move Duplicate Check Inside Transaction

### Location
File: `internal/services/wallet_service.go`  
Method: `CreditFromPaymentReferenceTest` (starting at line ~242)

---

## Step-by-Step Fix

### BEFORE (BUGGY - Lines ~263-293)

```go
// BUG A1: Moved idempotency check OUTSIDE transaction - creates TOCTOU race
exists, checkErr := s.walletRepo.TransactionExists(ctx, nil, reference)
if checkErr != nil {
    return checkErr
}
if exists {
    return nil
}

// GAP HERE - Other requests can pass the check!

err = s.db.Transaction(func(tx *gorm.DB) error {
    wallet, werr := s.walletRepo.FindByUserIDForUpdate(ctx, payment.UserID, tx)
    if werr != nil {
        return werr
    }
    // ... rest of transaction code ...
})
```

### AFTER (FIXED)

```go
// FIX A1: Move idempotency check INSIDE transaction with tx parameter
err = s.db.Transaction(func(tx *gorm.DB) error {
    // Check for duplicate INSIDE the transaction - this uses row-level locking
    log.Info("DUPLICATE_CHECK", "reference", reference, "timestamp", time.Now().Format("15:04:05.000000"))
    exists, checkErr := s.walletRepo.TransactionExists(ctx, tx, reference)
    if checkErr != nil {
        return checkErr
    }
    if exists {
        log.Info("duplicate detected inside transaction", "reference", reference)
        return nil // Idempotent: already processed
    }

    // Now insert - still inside the same transaction
    wallet, werr := s.walletRepo.FindByUserIDForUpdate(ctx, payment.UserID, tx)
    if werr != nil {
        return werr
    }
    // ... rest of transaction code ...
})
```

---

## Manual Edit Steps

1. **Open the file**:
   ```bash
   code internal/services/wallet_service.go
   ```

2. **Go to line ~263** (search for "BUG A1" or "TransactionExists")

3. **Cut these lines** (~263-271):
   ```go
   // BUG A1: Moved idempotency check OUTSIDE transaction - creates TOCTOU race
   exists, checkErr := s.walletRepo.TransactionExists(ctx, nil, reference)
   if checkErr != nil {
       return checkErr
   }
   if exists {
       return nil
   }
   
   ```

4. **Go to line ~273** (right after `err = s.db.Transaction(func(tx *gorm.DB) error {`)

5. **Paste the check and modify it**:
   ```go
   err = s.db.Transaction(func(tx *gorm.DB) error {
       // FIX A1: Check INSIDE transaction with row-level locking
       log.Info("DUPLICATE_CHECK", "reference", reference, "timestamp", time.Now().Format("15:04:05.000000"))
       exists, checkErr := s.walletRepo.TransactionExists(ctx, tx, reference)  // ← Changed nil to tx
       if checkErr != nil {
           return checkErr
       }
       if exists {
           log.Info("duplicate detected inside transaction", "reference", reference)
           return nil
       }
       
       // Continue with existing code
       wallet, werr := s.walletRepo.FindByUserIDForUpdate(ctx, payment.UserID, tx)
       // ...
   ```

6. **Key change**: Change `nil` to `tx` in the `TransactionExists` call:
   - BEFORE: `s.walletRepo.TransactionExists(ctx, nil, reference)`
   - AFTER: `s.walletRepo.TransactionExists(ctx, tx, reference)`

7. **Save the file** (Cmd+S or Ctrl+S)

---

## Explanation for Video

**Say while editing:**

> "The key change is moving this duplicate check from outside the transaction to inside it. 
> 
> By passing `tx` instead of `nil` to TransactionExists, we're telling the database to perform this check within the same transaction that will insert the record.
>
> PostgreSQL's row-level locking ensures that once the first request acquires the lock with `FindByUserIDForUpdate`, subsequent requests must wait. When they finally run their duplicate check, they'll see the record that the first request inserted, and they'll return success without reinserting.
>
> This eliminates the gap between checking and inserting that caused the race condition."

---

## Verify the Fix

After editing, rebuild and test:

```bash
# Stop the API (Ctrl+C)

# Rebuild
go build -o api ./cmd/api

# Reset test data
docker exec propvest_postgres psql -U propvest -d propvest -c \
  "DELETE FROM wallet_transactions WHERE reference = 'TEST-LOAD-001'; \
   UPDATE payments SET status = 'pending' WHERE reference = 'TEST-LOAD-001';"

# Start API
./api

# In another terminal, run test
go run test_concurrent_small.go
```

**Expected output:**
```
10 requests returned 200 OK
0 requests returned 500 Internal Server Error
```

---

## Alternative: Quick Switch (Not Recommended for Video)

If you want to avoid live coding, you can prepare a fixed version file and copy it:

```bash
# Before recording, create a backup with the fix
cp internal/services/wallet_service.go internal/services/wallet_service_FIXED.go
# (Edit wallet_service_FIXED.go to include the fix)

# During recording, to apply fix quickly
cp internal/services/wallet_service_FIXED.go internal/services/wallet_service.go
```

However, **live editing is more instructive** for viewers.

---

## Summary

**Problem**: Check happens outside transaction → race condition → 500 errors  
**Solution**: Move check inside transaction with `tx` parameter → row-level locking → no errors  
**Result**: Fully idempotent, no race condition, better user experience
