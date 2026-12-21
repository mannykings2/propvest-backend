# Mac/OrbStack Video Recording Guide

## Overview
This guide shows how to demonstrate the payment idempotency race condition fix on Mac with OrbStack using 100 concurrent webhook requests.

---

## Setup Before Recording

### 1. Prepare Your Workspace

```bash
cd ~/propvest-backend

# Ensure infrastructure is running
docker compose up -d postgres redis rabbitmq

# Verify
docker ps | grep propvest
```

### 2. Open Three Terminal Windows

**Terminal 1 - Code Editor:**
```bash
# Open the buggy version
code internal/services/wallet_service.go
# Scroll to line ~260 (CreditFromPaymentReferenceTest)
```

**Terminal 2 - API Server:**
```bash
cd ~/propvest-backend
# Ready to build and run API
```

**Terminal 3 - Test Runner:**
```bash
cd ~/propvest-backend
# Ready to run tests
```

### 3. Reset Test Data

```bash
docker exec propvest_postgres psql -U propvest -d propvest -c \
  "DELETE FROM wallet_transactions WHERE reference = 'TEST-LOAD-001'; \
   UPDATE payments SET status = 'pending' WHERE reference = 'TEST-LOAD-001';"
```

---

## Part 1: Demonstrate the Bug (3 minutes)

### Terminal 1: Show Buggy Code

Point out the problem in `CreditFromPaymentReferenceTest`:

```go
// Line ~263: BUG - Check OUTSIDE transaction
exists, checkErr := s.walletRepo.TransactionExists(ctx, nil, reference)
if checkErr != nil {
    return checkErr
}
if exists {
    return nil  // Early return if duplicate found
}

// GAP HERE - Other requests can pass the check!

err = s.db.Transaction(func(tx *gorm.DB) error {
    // Transaction starts HERE, but check happened BEFORE
    // Multiple requests can enter this block
})
```

**Say:** "The duplicate check happens outside the transaction. Multiple concurrent requests can all see 'no duplicate' and proceed to insert, causing a race condition."

### Terminal 2: Build and Start API

```bash
go build -o api ./cmd/api
./api
```

Wait for:
```
level=INFO msg="HTTP server listening" addr=:8081
```

### Terminal 3: Run Test

```bash
go run test_concurrent_small.go
```

**Point out the output:**
```
Starting 100 concurrent requests
100 connections obtained within <100ms window

Results:
~1-5 requests returned 200 OK
~95-99 requests returned 500 Internal Server Error  ← THE BUG
```

**Say:** "With 100 concurrent requests, the race condition is even more evident. Only 1-5 requests succeed, while 95+ fail with 500 errors because they all passed the duplicate check and tried to insert, violating the unique constraint."

### Terminal 3: Check Database

```bash
docker exec propvest_postgres psql -U propvest -d propvest -c \
  "SELECT COUNT(*) FROM wallet_transactions WHERE reference = 'TEST-LOAD-001';"
```

**Show output:**
```
 count 
-------
     1
```

**Say:** "Only 1 transaction was created thanks to the database constraint, but 5 requests saw errors. This is a Time-Of-Check-Time-Of-Use race condition."

---

## Part 2: Apply the Fix (4 minutes)

### Terminal 2: Stop API

Press `Ctrl+C` to stop the API.

### Terminal 1: Show the Fix

Navigate to the FIXED version or explain the fix:

```go
// FIX: Check INSIDE transaction
err = s.db.Transaction(func(tx *gorm.DB) error {
    // Check happens INSIDE the transaction with row locking
    log.Info("DUPLICATE_CHECK", "reference", reference)
    exists, checkErr := s.walletRepo.TransactionExists(ctx, tx, reference)
    if checkErr != nil {
        return checkErr
    }
    if exists {
        log.Info("duplicate detected inside transaction", "reference", reference)
        return nil  // Idempotent: already processed
    }

    // Insert - still in the same transaction
    wallet, werr := s.walletRepo.FindByUserIDForUpdate(ctx, payment.UserID, tx)
    // ... create transaction ...
})
```

**Say:** "The fix moves the duplicate check inside the transaction. The database's row-level lock ensures requests are processed serially. The first request inserts; subsequent requests see the duplicate and return success without reinserting."

### Terminal 1: Apply the Fix

**Option A - Live coding:**
1. Cut the duplicate check lines (263-271)
2. Paste them inside the transaction (after line ~270)
3. Change `nil` to `tx` in TransactionExists call
4. Add logging lines
5. Save file

**Option B - Use prepared fixed version:**
```bash
# In Terminal 2
cp internal/services/wallet_service_FIXED.go internal/services/wallet_service.go
```

### Terminal 3: Reset Test Data

```bash
docker exec propvest_postgres psql -U propvest -d propvest -c \
  "DELETE FROM wallet_transactions WHERE reference = 'TEST-LOAD-001'; \
   UPDATE payments SET status = 'pending' WHERE reference = 'TEST-LOAD-001';"
```

### Terminal 2: Rebuild and Start

```bash
go build -o api ./cmd/api
./api
```

Wait for server to start.

### Terminal 3: Run Test Again

```bash
go run test_concurrent_small.go
```

**Point out the output:**
```
100 requests returned 200 OK
0 requests returned 500 Internal Server Error  ← FIXED!
✓ True concurrency confirmed
```

**Say:** "Perfect! All 100 requests succeeded with no errors."

### Terminal 3: Verify Database

```bash
docker exec propvest_postgres psql -U propvest -d propvest -c \
  "SELECT COUNT(*) FROM wallet_transactions WHERE reference = 'TEST-LOAD-001';"
```

**Show output:**
```
 count 
-------
     1
```

**Say:** "Only 1 transaction created. The fix is fully idempotent and error-free."

---

## Part 3: Summary (1 minute)

### Terminal 1: Show Comparison

Open `TEST_RESULTS.md` and scroll to the comparison table:

| Version | 200 OK | 500 Error | Race Condition |
|---------|---------|-----------|----------------|
| BUGGY   | 1-5     | 95-99     | ✗ Yes          |
| FIXED   | 100     | 0         | ✓ No           |

**Say:** "By moving the idempotency check inside the database transaction:
1. We eliminated the race condition
2. Removed all errors
3. Made the webhook handler fully idempotent
4. Used PostgreSQL's built-in locking instead of application workarounds"

---

## Cleanup After Recording

```bash
# Stop API (Ctrl+C in Terminal 2)

# Stop containers
docker compose down

# Optional: Revert to buggy version
git checkout HEAD -- internal/services/wallet_service.go
```

---

## Tips for Recording

1. **Increase terminal font size** for better visibility
2. **Use split screen** - Code on left, terminals on right
3. **Pause briefly** after each command to show output
4. **Highlight the key lines** in the code editor
5. **Practice once** before final recording

---

## Screen Layout Recommendation

```
┌─────────────────────┬──────────────────────┐
│                     │   Terminal 2: API    │
│   Code Editor       │   (Server logs)      │
│   (Full height)     ├──────────────────────┤
│                     │   Terminal 3: Test   │
│                     │   (Test output)      │
└─────────────────────┴──────────────────────┘
```

Total Recording Time: ~8 minutes
