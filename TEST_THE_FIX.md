# Testing the Race Condition Fix

This guide shows you how to test the duplicate payment fix **before** recording your demo.

## What Was Fixed?

**The Bug (BEFORE):**
```go
// Line 164-170: Check OUTSIDE transaction (race window)
exists, checkErr := s.walletRepo.TransactionExists(ctx, nil, reference)
if checkErr != nil {
    return checkErr
}
if exists {
    return nil
}

// Line 211: Transaction starts HERE
err = s.db.Transaction(func(tx *gorm.DB) error {
    // ... credit wallet ...
})
```

**The Fix (AFTER):**
```go
// Transaction starts FIRST
err = s.db.Transaction(func(tx *gorm.DB) error {
    // Check INSIDE transaction with tx parameter - uses row locking
    log.Info("DUPLICATE_CHECK", "reference", reference, "timestamp", time.Now().Format("15:04:05.000000"))
    exists, checkErr := s.walletRepo.TransactionExists(ctx, tx, reference)
    if checkErr != nil {
        return checkErr
    }
    if exists {
        log.Info("duplicate detected inside transaction", "reference", reference)
        return nil
    }
    
    // ... credit wallet ...
})
```

**Key Change:** The duplicate check now runs **inside the transaction** and passes `tx` instead of `nil`. This means Postgres locks the query, preventing concurrent requests from both passing the check.

---

## Files Created

1. **`wallet_service_FIXED.go`** - The corrected version with the fix
2. **`wallet_service.go`** - The original buggy version (unchanged)

---

## How to Test the Fix

### Step 1: Backup Current (Buggy) Version

```powershell
# Already done - your current wallet_service.go is the buggy version
```

### Step 2: Apply the Fix

```powershell
# Replace the buggy version with the fixed version
Copy-Item internal\services\wallet_service_FIXED.go internal\services\wallet_service.go -Force
```

### Step 3: Rebuild and Restart the API

```powershell
# Stop the API (Ctrl+C if running)

# Rebuild
go build -o api.exe ./cmd/api

# Start with the FIXED code
.\api.exe
# Or use: make run
```

### Step 4: Run the Concurrency Test

In a **new terminal**:

```powershell
# Run 100 concurrent requests with the SAME reference
go run test_concurrent.go
```

**Expected Result with FIX:**
```
All 100 connections obtained within 28ms window
✓ True concurrency confirmed
✓ No client-side bottleneck detected

=== DATABASE CHECK ===
Transactions created: 1
✓ Only ONE transaction created (fix working!)
Wallet balance increased by exactly 5,000 naira
```

### Step 5: Check Server Logs

Look at the API logs - you should see:

```
DUPLICATE_CHECK reference=TEST-LOAD-001 timestamp=14:23:45.125234
DUPLICATE_CHECK reference=TEST-LOAD-001 timestamp=14:23:45.125567
DUPLICATE_CHECK reference=TEST-LOAD-001 timestamp=14:23:45.125891
...
duplicate detected inside transaction reference=TEST-LOAD-001
duplicate detected inside transaction reference=TEST-LOAD-001
```

**This proves:**
- Multiple requests hit the duplicate check simultaneously (microseconds apart)
- Only ONE succeeded in creating the transaction
- The others detected the duplicate **inside the transaction** and bailed out

---

## Step 6: Test the Buggy Version (For Comparison)

To verify the bug exists in the original:

```powershell
# Restore the BUGGY version
git checkout internal\services\wallet_service.go

# Rebuild
go build -o api.exe ./cmd/api

# Restart API
.\api.exe

# Run test again (new terminal)
go run test_concurrent.go
```

**Expected Result with BUG:**
```
All 100 connections obtained within 28ms window
✓ True concurrency confirmed

=== DATABASE CHECK ===
Transactions created: 2-5 (or more!)
✗ MULTIPLE transactions created (race condition!)
Wallet balance increased by 10,000-25,000 naira
```

---

## Verification Checklist

Before recording your demo, verify:

- [ ] **With FIX**: 100 concurrent requests → exactly 1 transaction
- [ ] **With FIX**: Server logs show "duplicate detected inside transaction"
- [ ] **With FIX**: Wallet balance increases by exactly 5,000 naira
- [ ] **With BUG**: 100 concurrent requests → 2+ transactions
- [ ] **With BUG**: Wallet balance increases by 10,000+ naira
- [ ] You understand the TOCTOU (Time-of-Check to Time-of-Use) race condition
- [ ] You can explain why moving the check inside the transaction fixes it

---

## Quick Test Script

Create `test-fix.ps1`:

```powershell
# Test the fix vs the bug

Write-Host "`n=== TESTING WITH FIX ===" -ForegroundColor Green
Copy-Item internal\services\wallet_service_FIXED.go internal\services\wallet_service.go -Force
go build -o api.exe ./cmd/api
Start-Process -FilePath ".\api.exe" -NoNewWindow
Start-Sleep -Seconds 3
go run test_concurrent.go
Stop-Process -Name "api" -Force

Write-Host "`n=== TESTING WITH BUG ===" -ForegroundColor Red
git checkout internal\services\wallet_service.go
go build -o api.exe ./cmd/api
Start-Process -FilePath ".\api.exe" -NoNewWindow
Start-Sleep -Seconds 3
go run test_concurrent.go
Stop-Process -Name "api" -Force

Write-Host "`nTest complete! Compare the results above." -ForegroundColor Cyan
```

Run it:
```powershell
.\test-fix.ps1
```

---

## Understanding the Fix

### Why Does This Work?

1. **Transaction Isolation**: When you pass `tx` to `TransactionExists`, the query runs **inside the transaction**
2. **Row-Level Locking**: Postgres locks any rows the query touches (via SELECT FOR UPDATE behavior)
3. **Serialization**: Only ONE concurrent request can hold the lock at a time
4. **Race Window Closed**: By the time the second request gets the lock, the first has already committed the transaction

### The Technical Term

This is called a **TOCTOU (Time-of-Check to Time-of-Use)** race condition:
- **Time of Check**: When you check if the transaction exists
- **Time of Use**: When you actually create the transaction
- **The Gap**: Between the check and the create, another request can sneak in

**The Fix**: Put the check and the create in the same atomic transaction with proper locking.

---

## For Your Recording

When explaining this in your video:

1. **Show the bug first** - run the test, get duplicates
2. **Explain the race window** - point to lines 164-170 vs 211
3. **Show the fix** - copy _FIXED.go over, rebuild
4. **Run the test again** - 100 requests → 1 transaction
5. **Show the logs** - "duplicate detected inside transaction"
6. **Explain why it works** - transaction isolation + locking

Good luck with your recording! 🎥
