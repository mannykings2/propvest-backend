# Project Files Summary

## 📋 Documentation Files

### For Video Recording (Mac/OrbStack)
| File | Purpose | When to Use |
|------|---------|------------|
| **00_README_VIDEO_RECORDING.md** | Master table of contents | START HERE - Overview of all documentation |
| **MAC_QUICK_START.md** | Quick setup guide | Before recording - Set up infrastructure |
| **MAC_VIDEO_GUIDE.md** | Complete recording script | During recording - Step-by-step guide |
| **APPLY_FIX.md** | How to apply the fix | During recording - Manual editing guide |
| **TEST_RESULTS.md** | Technical results & comparison | Reference - Expected test output |
| **CURRENT_STATUS.md** | Project status snapshot | Before transfer - Current state |

### Setup & Configuration
| File | Purpose |
|------|---------|
| **ORBSTACK_MAC_SETUP.md** | Full OrbStack installation and setup |
| **IMPORT_DATABASE_TO_MAC.md** | Database import instructions for DataGrip |
| **SIDE_BY_SIDE_COMPARISON.md** | Code diff and detailed explanation |

### General Documentation (Not for Video)
| File | Purpose |
|------|---------|
| **DEV-COMMANDS.md** | Development commands reference |
| **LOCAL_DEV_SETUP.md** | Windows/Podman local setup |
| **QUICK-START.md** | General quick start guide |
| **PAYSTACK_QUICK_START.md** | Paystack integration guide |
| **PAYSTACK_TEST_CARDS.md** | Paystack test card numbers |
| **POSTMAN_QUICKSTART.md** | Postman collection guide |

---

## 🔧 Code Files

### Source Code
| File | Purpose | Status |
|------|---------|--------|
| **internal/services/wallet_service.go** | Main service with BUGGY version | Active - Ready to fix |
| **internal/handlers/wallet.go** | HTTP handlers (includes test endpoint) | Active |
| **internal/routes/v1/routes.go** | Route definitions (includes /payment-test) | Active |

### Test Files
| File | Purpose | Status |
|------|---------|--------|
| **test_concurrent_small.go** | 10 concurrent webhook test | Ready to run |
| **test_concurrent.go** | 100 concurrent webhook test (optional) | Available |

---

## 🗄️ Database Files

| File | Purpose |
|------|---------|
| **duplicate_payments_simple.sql** | Seed data for testing (23 duplicate pairs) |
| **migrations/*** | Database schema migrations (40 files) |

---

## 🛠️ Configuration Files

| File | Purpose |
|------|---------|
| **.env.local** | Local environment configuration |
| **docker-compose.yml** | Infrastructure containers definition |
| **.gitignore** | Git ignore rules (includes *.exe) |

---

## 📊 Key Statistics

**Documentation:**
- Video recording guides: 6 files
- Setup guides: 3 files
- General docs: 6 files
- **Total: 15 markdown files**

**Code Status:**
- Current version: BUGGY (check outside transaction)
- Build status: ✅ Compiles successfully
- Test infrastructure: ✅ Ready
- Test endpoint: ✅ `/api/v1/webhooks/payment-test`

---

## 🎯 File Flow for Video Recording

### 1. Before Transfer to Mac
Read on Windows:
- `CURRENT_STATUS.md` - Understand what's ready
- `FILES_SUMMARY.md` (this file) - Know what files exist

### 2. After Transfer to Mac
Read these in order:
1. `00_README_VIDEO_RECORDING.md` - Master overview
2. `MAC_QUICK_START.md` - Setup infrastructure
3. `MAC_VIDEO_GUIDE.md` - Recording workflow

During recording:
- `APPLY_FIX.md` - How to apply the fix
- `TEST_RESULTS.md` - Expected output reference

---

## 🔍 Important Locations

### Bug Location
**File:** `internal/services/wallet_service.go`  
**Method:** `CreditFromPaymentReferenceTest`  
**Lines:** ~263-271 (duplicate check outside transaction)

### Fix Target
**Change:** Move lines 263-271 inside the transaction (after line 273)  
**Key modification:** Change `nil` to `tx` in `TransactionExists` call

### Test Endpoint
**Route:** `/api/v1/webhooks/payment-test`  
**Method:** POST  
**Purpose:** Bypass signature verification for testing

---

## 🗑️ Removed Files

These redundant files were cleaned up:
- ~~TASK_A1_RECORDING_SCRIPT.md~~ (Replaced by MAC_VIDEO_GUIDE.md)
- ~~TEST_THE_FIX.md~~ (Merged into TEST_RESULTS.md)
- ~~HOW_TO_TEST.md~~ (Replaced by MAC_QUICK_START.md)
- ~~QUICK_TEST_GUIDE.md~~ (Replaced by MAC_QUICK_START.md)
- ~~RUN_THE_TEST.md~~ (Merged into MAC_VIDEO_GUIDE.md)
- ~~FIX_SUMMARY.md~~ (Replaced by APPLY_FIX.md)
- ~~SWITCHING_VERSIONS.md~~ (Replaced by APPLY_FIX.md)
- ~~VIDEO_DEMO_SCRIPT.md~~ (Replaced by MAC_VIDEO_GUIDE.md)

---

## ✅ Verification Checklist

Before transferring to Mac:
- [x] Buggy version active in wallet_service.go
- [x] Code compiles successfully (api.exe builds)
- [x] Test script created (test_concurrent_small.go)
- [x] Test endpoint added (/api/v1/webhooks/payment-test)
- [x] Documentation complete and organized
- [x] Redundant files removed
- [x] Master README created
- [x] Build artifacts in .gitignore

After transfer to Mac:
- [ ] OrbStack installed
- [ ] Infrastructure started (docker compose up)
- [ ] Database has test payment
- [ ] API builds (go build)
- [ ] Test script runs
- [ ] Terminal font increased for recording

---

## 📞 Need Help?

**Can't find a file?**
- Check this summary
- Read `00_README_VIDEO_RECORDING.md`

**Setup issues on Mac?**
- See `MAC_QUICK_START.md` troubleshooting section
- Check `ORBSTACK_MAC_SETUP.md` for detailed setup

**Don't know what to do?**
1. Start with `00_README_VIDEO_RECORDING.md`
2. Follow `MAC_QUICK_START.md`
3. Record using `MAC_VIDEO_GUIDE.md`

---

Generated: 2026-12-21  
Platform: Mac/OrbStack  
Status: ✅ Ready for Recording
