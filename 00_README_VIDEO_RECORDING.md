# Task A1: Payment Idempotency Race Condition Fix

## 📹 Video Recording Documentation

This folder contains all documentation for demonstrating and recording the payment idempotency race condition fix.

---

## 🚀 Quick Start for Mac/OrbStack

### New to this project?

1. **[00_README_VIDEO_RECORDING.md](./00_README_VIDEO_RECORDING.md)** ⭐ **START HERE**
   - Master table of contents
   - Overview of all documentation
   - Recording workflow summary
   - Pre-recording checklist

2. **[MAC_QUICK_START.md](./MAC_QUICK_START.md)** 🔧 **SETUP GUIDE**
   - Infrastructure setup (5 minutes)
   - Build and run API
   - Run concurrency test
   - Troubleshooting

3. **[MAC_VIDEO_GUIDE.md](./MAC_VIDEO_GUIDE.md)** 🎬 **RECORDING SCRIPT**
   - Complete step-by-step recording guide (~8 minutes)
   - Terminal layout and commands
   - What to say and show

4. **[APPLY_FIX.md](./APPLY_FIX.md)** 🔨 **FIXING GUIDE**
   - Manual editing steps
   - Code changes explained
   - Verification steps

---

## 📚 All Documentation Files

### Essential (For Video)
- **[00_README_VIDEO_RECORDING.md](./00_README_VIDEO_RECORDING.md)** - Master TOC and overview
- **[MAC_QUICK_START.md](./MAC_QUICK_START.md)** - Setup infrastructure on Mac
- **[MAC_VIDEO_GUIDE.md](./MAC_VIDEO_GUIDE.md)** - Complete recording script
- **[APPLY_FIX.md](./APPLY_FIX.md)** - How to apply the fix
- **[TEST_RESULTS.md](./TEST_RESULTS.md)** - Expected results and comparison
- **[CURRENT_STATUS.md](./CURRENT_STATUS.md)** - Project status snapshot
- **[FILES_SUMMARY.md](./FILES_SUMMARY.md)** - Complete file inventory

### Setup Reference
- **[ORBSTACK_MAC_SETUP.md](./ORBSTACK_MAC_SETUP.md)** - Full OrbStack installation
- **[IMPORT_DATABASE_TO_MAC.md](./IMPORT_DATABASE_TO_MAC.md)** - Database import guide
- **[SIDE_BY_SIDE_COMPARISON.md](./SIDE_BY_SIDE_COMPARISON.md)** - Code diff explanation

### General (Not for Video)
- **[DEV-COMMANDS.md](./DEV-COMMANDS.md)** - Development commands
- **[LOCAL_DEV_SETUP.md](./LOCAL_DEV_SETUP.md)** - Windows/Podman setup
- **[QUICK-START.md](./QUICK-START.md)** - General quick start
- **[PAYSTACK_QUICK_START.md](./PAYSTACK_QUICK_START.md)** - Paystack integration
- **[PAYSTACK_TEST_CARDS.md](./PAYSTACK_TEST_CARDS.md)** - Test card numbers
- **[POSTMAN_QUICKSTART.md](./POSTMAN_QUICKSTART.md)** - Postman collection

---

## 🎯 Recording Workflow (8 minutes)

### Part 1: Demonstrate Bug (~3 min)
1. Show buggy code (check outside transaction)
2. Build and start API
3. Run test → **1-5 OK, 95-99 errors** ⚠️
4. Explain TOCTOU race condition

### Part 2: Apply Fix (~4 min)
1. Show/apply fix (move check inside transaction)
2. Rebuild and restart API
3. Run test → **100 OK, 0 errors** ✅
4. Explain row-level locking solution

### Part 3: Summary (~1 min)
1. Show comparison table
2. Explain benefits of the fix

---

## ✅ Current Status

- **Code**: BUGGY version (ready to fix on camera)
- **Build**: ✅ Compiles successfully
- **Test**: ✅ `test_concurrent_small.go` ready (100 concurrent requests)
- **Docs**: ✅ All guides created and organized
- **Platform**: Ready for Mac/OrbStack transfer

---

## 🔧 Key Test Commands (Mac)

```bash
# Start infrastructure
docker compose up -d postgres redis rabbitmq

# Reset test data
docker exec propvest_postgres psql -U propvest -d propvest -c \
  "DELETE FROM wallet_transactions WHERE reference = 'TEST-LOAD-001'; \
   UPDATE payments SET status = 'pending' WHERE reference = 'TEST-LOAD-001';"

# Build & run API
go build -o api ./cmd/api
./api

# Run test (100 concurrent requests)
go run test_concurrent_small.go

# Check database
docker exec propvest_postgres psql -U propvest -d propvest -c \
  "SELECT COUNT(*) FROM wallet_transactions WHERE reference = 'TEST-LOAD-001';"
```

---

## 📊 Expected Results

| Version | 200 OK | 500 Error | DB Count | Race Condition |
|---------|---------|-----------|----------|----------------|
| BUGGY   | 1-5     | 95-99     | 1        | ✗ Yes          |
| FIXED   | 100     | 0         | 1        | ✓ No           |

---

## 💡 The Fix Explained

**Problem**: Check happens OUTSIDE transaction → multiple requests pass → race condition → errors

**Solution**: Move check INSIDE transaction with `tx` parameter → row-level locking → serial execution → no errors

**Result**: Fully idempotent, no race condition, better user experience

---

## 📞 Need Help?

1. **Setup issues**: See [MAC_QUICK_START.md](./MAC_QUICK_START.md) troubleshooting
2. **Recording questions**: Follow [MAC_VIDEO_GUIDE.md](./MAC_VIDEO_GUIDE.md)
3. **File inventory**: Check [FILES_SUMMARY.md](./FILES_SUMMARY.md)
4. **Technical details**: Read [TEST_RESULTS.md](./TEST_RESULTS.md)

---

**Ready to record? Start with [00_README_VIDEO_RECORDING.md](./00_README_VIDEO_RECORDING.md)!** 🎥
