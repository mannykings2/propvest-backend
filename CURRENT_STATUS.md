# Current Status: Ready for Video Recording

## ✅ Current State

### Code Status
- **Active Version**: BUGGY (reverted from git)
- **Location**: `internal/services/wallet_service.go`
- **Test Method**: `CreditFromPaymentReferenceTest` (line ~242-325)
- **Bug Type**: TOCTOU race condition - duplicate check OUTSIDE transaction
- **Build Status**: ✅ Compiles successfully

### Fixed Version Backup
- **Location**: `internal/services/wallet_service_FIXED.go`
- **Status**: Available for quick switch during recording
- **Difference**: Duplicate check moved INSIDE transaction with row-level locking

### Test Infrastructure
- **Test Script**: `test_concurrent_small.go` (10 concurrent requests)
- **Test Endpoint**: `/api/v1/webhooks/payment-test` (bypasses signature verification)
- **Test Reference**: `TEST-LOAD-001`
- **Database**: PostgreSQL with unique constraint on `wallet_transactions.reference`

---

## 📁 Documentation Files

### For Mac/OrbStack Video Recording
1. **00_README_VIDEO_RECORDING.md** - Master table of contents and overview
2. **MAC_QUICK_START.md** - Quick setup guide for Mac/OrbStack
3. **MAC_VIDEO_GUIDE.md** - Complete recording script with terminal commands
4. **TEST_RESULTS.md** - Technical results and comparison

### Setup References
5. **ORBSTACK_MAC_SETUP.md** - Full OrbStack installation and configuration
6. **IMPORT_DATABASE_TO_MAC.md** - Database import instructions for DataGrip
7. **SIDE_BY_SIDE_COMPARISON.md** - Code diff and explanation

### General Documentation (Not for Video)
- DEV-COMMANDS.md
- LOCAL_DEV_SETUP.md
- QUICK-START.md
- PAYSTACK_QUICK_START.md
- PAYSTACK_TEST_CARDS.md
- POSTMAN_QUICKSTART.md

---

## 🎬 Ready to Record?

### Pre-Flight Check

```bash
# On your Mac, verify setup:

# 1. Infrastructure running?
docker ps | grep propvest
# Should show: postgres, redis, rabbitmq

# 2. Test payment exists?
docker exec propvest_postgres psql -U propvest -d propvest -c \
  "SELECT reference, status FROM payments WHERE reference = 'TEST-LOAD-001';"
# Should show: TEST-LOAD-001 | pending

# 3. No existing test transactions?
docker exec propvest_postgres psql -U propvest -d propvest -c \
  "SELECT COUNT(*) FROM wallet_transactions WHERE reference = 'TEST-LOAD-001';"
# Should show: 0

# 4. API builds?
go build -o api ./cmd/api
# Should complete without errors

# 5. Test script ready?
go run test_concurrent_small.go
# Should connect and complete (may show errors if API not running)
```

---

## 🔄 Switch Between Versions

### During Recording - Option A: Live Coding
Manually edit `internal/services/wallet_service.go`:
1. Find line ~263: `exists, checkErr := s.walletRepo.TransactionExists(ctx, nil, reference)`
2. Cut lines 263-271 (the duplicate check block)
3. Paste inside the transaction (after line ~271)
4. Change `nil` to `tx` in the TransactionExists call: `s.walletRepo.TransactionExists(ctx, tx, reference)`
5. Save and rebuild

### During Recording - Option B: Quick Switch
```bash
# Apply fix instantly
cp internal/services/wallet_service_FIXED.go internal/services/wallet_service.go
go build -o api ./cmd/api
```

### After Recording - Revert to Buggy
```bash
git checkout HEAD -- internal/services/wallet_service.go
```

---

## 📊 Expected Test Results

### With BUGGY Version (Current)
```bash
go run test_concurrent_small.go
```
**Output:**
```
Starting 10 concurrent requests
All 10 connections obtained within 0ms window
✓ True concurrency confirmed

Results:
5 requests returned 200 OK
5 requests returned 500 Internal Server Error  ← THE BUG

Database count: 1 transaction
```

**What happens:**
- 10 requests check for duplicates outside transaction
- All see "no duplicate"
- All try to insert
- First 5 succeed or queue
- Last 5 hit unique constraint violation → 500 error

### With FIXED Version
```bash
cp internal/services/wallet_service_FIXED.go internal/services/wallet_service.go
go build -o api ./cmd/api
# Reset data, restart API, run test
```
**Output:**
```
Starting 10 concurrent requests
All 10 connections obtained within <100ms window
✓ True concurrency confirmed

Results:
10 requests returned 200 OK
0 requests returned 500 Internal Server Error  ← FIXED!

Database count: 1 transaction
```

**What happens:**
- 10 requests start transactions
- First acquires wallet row lock
- First checks for duplicates (none found) and inserts
- First commits and releases lock
- Next 9 acquire lock serially
- Each checks for duplicates (found) and returns success without inserting
- All requests return 200 OK, no errors

---

## 🎯 Recording Flow Summary

1. **Setup** (before recording):
   - Start infrastructure: `docker compose up -d`
   - Reset test data
   - Open 3 terminals (code editor, API, test runner)

2. **Part 1** - Demonstrate Bug (~3 min):
   - Show buggy code (check outside transaction)
   - Build and start API
   - Run test → see 5 errors
   - Check database → only 1 transaction created
   - Explain TOCTOU race condition

3. **Part 2** - Apply Fix (~4 min):
   - Show/apply fix (move check inside transaction)
   - Reset test data
   - Rebuild and restart API
   - Run test → all 10 succeed
   - Check database → still 1 transaction
   - Explain how row-level locking solves it

4. **Part 3** - Summary (~1 min):
   - Show comparison table
   - Explain benefits: no errors, fully idempotent, uses database features

---

## 🚀 Next Steps

1. **On your Mac**: Follow **MAC_QUICK_START.md** to set up infrastructure
2. **Review**: Read **MAC_VIDEO_GUIDE.md** for complete recording script
3. **Practice**: Run through the workflow once before recording
4. **Record**: Follow the 3-part structure in MAC_VIDEO_GUIDE.md
5. **Reference**: Use **TEST_RESULTS.md** for detailed technical information

---

## ✅ Verification

Current repository state verified on Windows:
- ✅ Buggy version active in `wallet_service.go`
- ✅ Fixed version saved as `wallet_service_FIXED.go`
- ✅ Test endpoint added to routes
- ✅ Test script created and working
- ✅ Documentation complete and organized
- ✅ Redundant files removed
- ✅ Master README created (00_README_VIDEO_RECORDING.md)

**Ready for transfer to Mac and video recording!** 🎥

---

Generated: 2026-12-21
Status: ✅ Ready for Recording
Platform: Mac/OrbStack
