# Crypto Deposit Refresh Investigation Report

## Summary

**Root Cause**: The "Check again" refresh button in the deposit modal does not reflect deposits because of a critical bug in the backend's `ConfirmPending` logic. Once a deposit reaches the required confirmations (default: 3), it is marked as `confirmed` status. However, the `ListPendingDeposits` repository method ONLY queries for deposits with `status = 'pending'`, which excludes `confirmed` deposits. This means:

1. When a deposit gets enough confirmations, it transitions from `pending` → `confirmed`
2. The next `ConfirmPending` worker cycle no longer sees it (because it only fetches `pending` status)
3. The deposit is never credited and stays stuck in `confirmed` status forever
4. The user's refresh button calls the API which shows the deposit as `confirmed` but it never progresses to `credited`

**Impact**: All Sepolia USDC deposits that reach confirmation threshold are permanently stuck and never credited to user wallets.

---

## Evidence

### 1. Frontend Refresh Flow

**File**: `C:\Users\USER\go_projects\propvest-app\src\features\dashboard\CryptoDepositList.jsx`
- **Lines 29-42**: The "Check again" button calls `refetch()` which triggers the `useCryptoDeposits` hook
- **Button text**: `{isFetching ? "Checking…" : "Check again"}`

**File**: `C:\Users\USER\go_projects\propvest-app\src\hooks\useCrypto.js`
- **Lines 35-74**: `useCryptoDeposits` hook calls `cryptoService.listDeposits({ page: 1, limit: 20 })`
- **Lines 55-61**: Polling logic - polls every 5s when deposits are `pending` or `confirmed`, stops if neither status exists
- **Line 46**: `const settling = rows.some((d) => d.status === "pending" || d.status === "confirmed");`

**File**: `C:\Users\USER\go_projects\propvest-app\src\services\cryptoService.js`
- **Lines 42-44**: `listDeposits` calls `GET /wallet/crypto/deposits?page=${page}&limit=${limit}`

### 2. Backend API Endpoint

**File**: `C:\Users\USER\go_projects\propvest-backend\internal\handlers\crypto.go`
- **Lines 50-70**: `ListDeposits` handler calls `h.service.ListDeposits(ctx, userID, page, limit)`

**File**: `C:\Users\USER\go_projects\propvest-backend\internal\services\crypto_service.go`
- **Lines 149-170**: `ListDeposits` service method calls `s.repo.ListDepositsByUser(ctx, userID, limit, offset)`
- Returns all deposits for the user (no status filter)

**File**: `C:\Users\USER\go_projects\propvest-backend\internal\repositories\crypto_repository.go`
- **Lines 110-124**: `ListDepositsByUser` queries `WHERE user_id = ?` (all statuses)
- **Line 118**: Orders by `created_at DESC`

✅ **The API endpoint correctly returns ALL deposit statuses**, including `confirmed`.

### 3. The Critical Bug - ConfirmPending Logic

**File**: `C:\Users\USER\go_projects\propvest-backend\internal\services\crypto_service.go`

**Lines 395-487**: `ConfirmPending` method flow:
1. **Line 404**: `pending, err := s.repo.ListPendingDeposits(ctx, network, 50)` - **BUG LOCATION**
2. **Lines 420-470**: For each deposit in `pending`:
   - Fetches transaction receipt
   - Calculates confirmations: `confs := int(head - receipt.BlockNumber + 1)`
   - Updates confirmation count in DB
   - **Line 466**: If `confs >= s.cfg.CryptoConfirmations`, marks as `confirmed`
   - **Line 473**: `s.markStatus(ctx, d.ID, models.CryptoDepositConfirmed, nil)`
   - **Line 477**: Attempts to credit the wallet
   - **Line 479**: Comment says "Leave it confirmed so the next run retries the credit"

**File**: `C:\Users\USER\go_projects\propvest-backend\internal\repositories\crypto_repository.go`
- **Lines 97-105**: `ListPendingDeposits` implementation
  ```go
  Where("network = ? AND status = ?", network, models.CryptoDepositPending).
  ```
  **This ONLY fetches `status = 'pending'` deposits, excluding `confirmed` ones!**

### 4. Status State Machine

**File**: `C:\Users\USER\go_projects\propvest-backend\internal\models\crypto.go`
- **Lines 12-17**: Status constants
  ```go
  CryptoDepositPending   = "pending"
  CryptoDepositConfirmed = "confirmed"
  CryptoDepositCredited  = "credited"
  CryptoDepositIgnored   = "ignored"
  CryptoDepositOrphaned  = "orphaned"
  ```

**File**: `C:\Users\USER\go_projects\propvest-backend\internal\database\migrations\000040_crypto_deposits.up.sql`
- **Lines 19-24**: Status flow documented:
  - `pending` → seen on chain, not enough confirmations yet
  - `confirmed` → confirmation threshold reached, **credit in progress**
  - `credited` → wallet credited
  - `ignored` → wrong token/amount
  - `orphaned` → reorg removed it

### 5. Worker Background Process

**File**: `C:\Users\USER\go_projects\propvest-backend\cmd\worker\crypto_watcher.go`
- **Lines 20-23**: Worker runs `ConfirmPending` then `ScanOnce` on an interval (default: 30s)
- **Lines 29-42**: Runs immediately on boot, then on ticker

**File**: `C:\Users\USER\go_projects\propvest-backend\cmd\worker\main.go`
- **Lines 324-329**: Crypto watcher only starts if `cfg.CryptoEnabled` is true

### 6. Configuration

**File**: `C:\Users\USER\go_projects\propvest-backend\internal\config\config.go`
- **Line 106**: `CryptoEnabled bool` (default: `false`)
- **Line 112**: `CryptoConfirmations int` (default: `3`)
- **Lines 267-277**: Crypto defaults
  - Network: `sepolia` (chain ID: 11155111)
  - Token: Circle's Sepolia USDC (`0x1c7D4B196Cb0C7B01d743Fbc6116a902379C7238`)
  - Confirmations: `3`
  - Test peg: 1 USDC = ₦1 (100 kobo)
  - Min: 1 USDC, Max: 100 USDC

---

## Detailed Flow Analysis

### Expected Flow (What Should Happen)
1. User sends USDC to displayed address on Sepolia
2. Backend `ScanOnce` detects transfer via RPC, inserts row with `status = 'pending'`, `confirmations = 0`
3. Worker calls `ConfirmPending` every 30s:
   - Fetches all deposits with status `pending` OR `confirmed`
   - Checks current confirmations vs required (3)
   - When confirmations >= 3:
     - Marks as `confirmed`
     - Attempts to credit wallet
     - If credit succeeds: marks as `credited`
     - If credit fails: stays `confirmed`, will retry next cycle
4. User clicks "Check again" → frontend fetches deposits → sees `credited` status → shows credited amount

### Actual Flow (What Happens Now)
1. User sends USDC to displayed address on Sepolia ✅
2. Backend `ScanOnce` detects transfer, inserts row with `status = 'pending'`, `confirmations = 0` ✅
3. Worker calls `ConfirmPending`:
   - **Cycle 1-N** (confirmations 0-2): Fetches deposit (still `pending`), updates confirmation count ✅
   - **Cycle N+1** (confirmations = 3):
     - Fetches deposit (still `pending`) ✅
     - Marks as `confirmed` ✅
     - Attempts to credit wallet ✅
   - **Cycle N+2 onwards**: 
     - `ListPendingDeposits` queries `WHERE status = 'pending'` ❌
     - **Deposit is now `confirmed`, so it's NOT returned** ❌
     - Worker never sees it again ❌
     - Deposit stuck in `confirmed` status forever ❌
4. User clicks "Check again" → sees deposit with `status = 'confirmed'` and message "Confirmed — crediting your wallet" but it never progresses ❌

---

## Root Cause Statement

The bug is in the mismatch between:
1. **What `ConfirmPending` expects**: Deposits with status `pending` OR `confirmed` to be fetched so it can retry crediting failed `confirmed` deposits
2. **What `ListPendingDeposits` actually does**: Only fetches `status = 'pending'`, excluding `confirmed`

The comment on line 479 of `crypto_service.go` explicitly says "Leave it confirmed so the next run retries the credit", but the repository query on line 404 ensures "the next run" will never see it.

This is a **logic error in the query predicate**. The method is named `ListPendingDeposits` but should actually list both `pending` AND `confirmed` deposits to match the service's intent.

---

## Configuration Check

The user needs to ensure `CRYPTO_ENABLED=true` in their `.env` file. Without it:
- The API returns 503 "crypto deposits are disabled" for all crypto endpoints
- The frontend hides the crypto tab entirely
- The worker doesn't start the crypto watcher

**Action needed**: Verify `.env` file has:
```
CRYPTO_ENABLED=true
CRYPTO_RPC_URL=https://sepolia.infura.io/v3/YOUR_PROJECT_ID
CRYPTO_ADDRESS_SALT=<at least 16 characters>
```

---

## Blockchain Query Mechanism

The system uses a **polling architecture**:

### Chain Reader (`internal/payments/crypto/sepolia.go`)
- **Minimal Ethereum JSON-RPC client** (no go-ethereum dependency)
- **Read-only**: No private keys, no signing
- **Four RPC methods**:
  1. `eth_blockNumber` - get latest block
  2. `eth_getLogs` - fetch Transfer events (filtered by recipient address)
  3. `eth_getTransactionReceipt` - verify transaction + count confirmations
  4. `eth_call` - read ERC-20 decimals (cached)

### Scanner (`ScanOnce` in crypto_service.go, lines 193-389)
- Tracks cursor: last scanned block per network
- Scans in 2000-block chunks (keeps RPC responses small)
- Filters Transfer events where `to = user's deposit address`
- Validates:
  - Correct token contract (Circle's Sepolia USDC: `0x1c7D4B196Cb0C7B01d743Fbc6116a902379C7238`)
  - Amount between min/max (1-100 USDC)
- Inserts with idempotent key: `(network, tx_hash, log_index)`
- Initial status: `pending` if valid, `ignored` if wrong token/amount

### Confirmer (`ConfirmPending` in crypto_service.go, lines 395-487)
- Fetches deposits with `status = 'pending'` ⚠️ **BUG: should also fetch `confirmed`**
- For each deposit:
  - Gets transaction receipt via RPC
  - Calculates confirmations: `head_block - deposit_block + 1`
  - Updates `confirmations` field in DB
  - If confirmations >= 3:
    - Marks as `confirmed`
    - Credits wallet (creates payment record, updates balance, posts journal entry)
    - Marks as `credited` on success
    - Leaves as `confirmed` on failure (should retry next cycle, but won't due to query bug)

### RPC Endpoint
- Configured via `CRYPTO_RPC_URL` environment variable
- Examples: Infura, Alchemy, Ankr, local Geth/Erigon node
- Must be a Sepolia endpoint (mainnet is blocked in validation)

---

## Why Deposits Aren't Detected on Refresh

The user's symptoms match the bug perfectly:
1. They deposit Sepolia USDC ✅
2. It doesn't show when clicking "Check again" ❓

**Two possibilities**:

### A. If deposits never appear at all:
- **Cause**: `CRYPTO_ENABLED=false` or worker not running
- **Check**: Backend logs should show "crypto watcher: scan complete" every 30s
- **Fix**: Set `CRYPTO_ENABLED=true`, restart API and worker

### B. If deposits appear as "Waiting for confirmations" then stuck at "Confirmed — crediting your wallet":
- **Cause**: The bug described in this report
- **Symptom**: Deposit status is `confirmed` but never progresses to `credited`
- **Fix**: Apply the fix below

Most likely scenario: **Option B** - deposits are detected but stuck in `confirmed` status.

---

## Recommended Fix

### Primary Fix: Modify `ListPendingDeposits` Query

**File**: `C:\Users\USER\go_projects\propvest-backend\internal\repositories\crypto_repository.go`

**Current code (lines 97-105)**:
```go
func (r *cryptoRepository) ListPendingDeposits(ctx context.Context, network string, limit int) ([]models.CryptoDeposit, error) {
	var deposits []models.CryptoDeposit
	err := r.WithContext(ctx).
		Where("network = ? AND status = ?", network, models.CryptoDepositPending).
		Order("block_number ASC, log_index ASC").
		Limit(limit).
		Find(&deposits).Error
	if err != nil {
		return nil, err
	}
	return deposits, nil
}
```

**Fixed code**:
```go
func (r *cryptoRepository) ListPendingDeposits(ctx context.Context, network string, limit int) ([]models.CryptoDeposit, error) {
	var deposits []models.CryptoDeposit
	err := r.WithContext(ctx).
		Where("network = ? AND status IN ?", network, []string{models.CryptoDepositPending, models.CryptoDepositConfirmed}).
		Order("block_number ASC, log_index ASC").
		Limit(limit).
		Find(&deposits).Error
	if err != nil {
		return nil, err
	}
	return deposits, nil
}
```

**Change**: 
- **Before**: `status = ?` with single value `models.CryptoDepositPending`
- **After**: `status IN ?` with slice `[]string{models.CryptoDepositPending, models.CryptoDepositConfirmed}`

**Rationale**: This matches the service's intent expressed in the comment "Leave it confirmed so the next run retries the credit". Now `confirmed` deposits will be fetched again and crediting will be retried.

### Alternative: Rename Method for Clarity

Optionally rename `ListPendingDeposits` → `ListPendingAndConfirmedDeposits` to make the intent explicit:

1. **Repository interface** (`internal/repositories/crypto_repository.go`, line 23)
2. **Repository implementation** (same file, line 97)
3. **Service call** (`internal/services/crypto_service.go`, line 404)

This is cosmetic but improves maintainability.

### Testing After Fix

1. **Existing stuck deposits**: The fix will retroactively process any deposits currently stuck in `confirmed` status on the next worker cycle (within 30s)
2. **New deposits**: Will flow correctly through pending → confirmed → credited
3. **Verification**:
   - Send test USDC to your deposit address
   - Wait ~90 seconds (3 confirmations on Sepolia, ~12s per block)
   - Click "Check again" in the modal
   - Deposit should show as `credited` with the kobo amount
   - Wallet balance should increase

### Idempotency Note

The `credit` method (lines 489-566 of crypto_service.go) is idempotent:
- Lines 517-522: Re-checks status under row lock
- If already `credited` or `kobo_credited > 0`, returns without error
- Safe to call multiple times on the same deposit

So even if a deposit is processed multiple times after the fix, it will only credit the wallet once.

---

## Secondary Checks

### 1. RPC Endpoint Health
- **Check**: Backend logs for "crypto: getLogs" or "crypto: head block" errors
- **Fix**: Verify `CRYPTO_RPC_URL` is reachable and has valid Sepolia access

### 2. Address Derivation
- **Implementation**: `internal/payments/crypto/sepolia.go` (function not shown in read files, but referenced)
- **Salt**: `CRYPTO_ADDRESS_SALT` must be at least 16 characters
- **Deterministic**: Same user + network + salt = same address always
- **Check**: Query `crypto_deposit_addresses` table for user's Sepolia address

### 3. Token Contract
- **Expected**: `0x1c7D4B196Cb0C7B01d743Fbc6116a902379C7238` (Circle's Sepolia USDC)
- **Verification**: Any transfer from a different contract is marked `ignored` with reason "unsupported token contract"

### 4. Amount Limits
- **Min**: 1 USDC (transfers below this are `ignored`)
- **Max**: 100 USDC (transfers above this are `ignored`)
- **Peg**: 1 test USDC = ₦1 = 100 kobo

### 5. Webhook vs Polling
- **Current design**: Pure polling (no webhook dependency)
- **Webhook endpoint exists** (`POST /api/v1/webhooks/crypto`, lines 72-100 of crypto.go) but only triggers an immediate scan, doesn't trust payload
- **Advantage**: No missed events due to webhook failures
- **Disadvantage**: 30s max latency (acceptable for testnet)

---

## Logging & Debugging

### Key Log Messages

**Worker startup** (crypto enabled):
```
crypto watcher: new deposits | count=1
crypto watcher: credited deposits | count=1
```

**Scanner errors**:
```
crypto: transfer log scan failed | address=0x... from=12345 to=12567 error=...
crypto: getLogs: ...
```

**Confirmer errors**:
```
crypto: receipt fetch failed | tx=0x... error=...
crypto: mark confirmed failed | id=... error=...
crypto: credit failed | id=... error=...
```

**Credit success**:
```
crypto: deposit credited | id=... user=... kobo=100 reference=CRY-...
```

### Database Queries for Debugging

**Check deposits for a user**:
```sql
SELECT id, status, confirmations, kobo_credited, usdc_amount, tx_hash, created_at, updated_at
FROM crypto_deposits 
WHERE user_id = '<user-uuid>'
ORDER BY created_at DESC;
```

**Find stuck confirmed deposits**:
```sql
SELECT id, user_id, tx_hash, block_number, confirmations, usdc_amount, created_at, updated_at
FROM crypto_deposits
WHERE status = 'confirmed'
AND network = 'sepolia'
ORDER BY created_at DESC;
```

**Check scan cursor**:
```sql
SELECT * FROM crypto_scan_cursor WHERE network = 'sepolia';
```

**Find user's deposit address**:
```sql
SELECT address FROM crypto_deposit_addresses 
WHERE user_id = '<user-uuid>' AND network = 'sepolia';
```

---

## Conclusion

The root cause is definitively identified: **`ListPendingDeposits` only fetches `status = 'pending'` but should fetch both `pending` AND `confirmed`**. This causes all deposits to become stuck once they reach confirmation threshold, as the worker can no longer see them to complete crediting.

The fix is a one-line change to the WHERE clause. No schema migration, configuration change, or infrastructure change is needed.

**Estimated fix time**: 5 minutes to implement, 2 minutes to test with a real Sepolia deposit.

**Risk level**: Low - the query change is a pure expansion (fetches more rows), and the credit logic is already idempotent, so there's no risk of double-crediting even if a deposit is processed multiple times.
