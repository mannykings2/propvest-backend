# INTRODUCE ALL 23 BUGS - STEP BY STEP GUIDE

Execute these changes in order. Each bug is independent and can be verified separately.

---

## CATEGORY A: CONCURRENCY & RACE CONDITIONS

### BUG A1: Payment Idempotency Race

**File**: `internal/services/wallet_service.go`

**Find this code** (around line 200-220):
```go
// 4. Atomically credit the wallet + write the ledger row + mark payment done.
err = s.db.Transaction(func(tx *gorm.DB) error {
    // Idempotency backstop at the ledger level: unique reference.
    exists, terr := s.walletRepo.TransactionExists(ctx, tx, reference)
    if terr != nil {
        return terr
    }
    if exists {
        return nil // already credited in a previous delivery
    }
    wallet, werr := s.walletRepo.FindByUserIDForUpdate(ctx, payment.UserID, tx)
```

**Replace with**:
```go
// BUG A1: Moved idempotency check OUTSIDE transaction - creates TOCTOU race
// Two concurrent webhooks can both pass the check and both credit the wallet
exists, checkErr := s.walletRepo.TransactionExists(ctx, nil, reference)
if checkErr != nil {
    return checkErr
}
if exists {
    // Already processed - return early
    return nil
}

// 4. Atomically credit the wallet + write the ledger row + mark payment done.
err = s.db.Transaction(func(tx *gorm.DB) error {
    // Check now outside tx - both concurrent requests can pass the check!
    wallet, werr := s.walletRepo.FindByUserIDForUpdate(ctx, payment.UserID, tx)
```

**Commit**:
```bash
git add internal/services/wallet_service.go
git commit -m "BUG A1: Move TransactionExists outside transaction (idempotency race)"
```

---

### BUG A2: Earnings Transfer Negative Balance

**File**: `internal/services/wallet_service.go`

**Find** `TransferEarnings` method (around line 580):
```go
err := s.db.Transaction(func(tx *gorm.DB) error {
    wallet, werr := s.walletRepo.FindByUserIDForUpdate(ctx, userID, tx)
```

**Replace with**:
```go
err := s.db.Transaction(func(tx *gorm.DB) error {
    // BUG A2: Removed FOR UPDATE lock - allows concurrent negative balance
    // Two concurrent transfers can both read same balance and both deduct
    wallet, werr := s.walletRepo.FindByUserID(ctx, userID)
```

**Commit**:
```bash
git add internal/services/wallet_service.go
git commit -m "BUG A2: Remove FOR UPDATE lock in TransferEarnings (negative balance race)"
```

---

### BUG A3: Property Over-Investment Race

**File**: `internal/services/investment_service.go`

**Find** where investment checks property capacity (look for `FindByIDForUpdate` or capacity check).

**Strategy**: Either remove the `FOR UPDATE` lock on property, or move the capacity check outside the transaction.

**Search for the pattern**:
```bash
# Find the investment creation logic
grep -n "TotalInvested" internal/services/investment_service.go
grep -n "TargetAmount" internal/services/investment_service.go
```

If the code currently locks property with `FindByIDForUpdate`, change it to `FindByID`.
If the check is inside a transaction, move it outside.

**Example change** (adjust to match your actual code):
```go
// BEFORE (correct):
err := s.db.Transaction(func(tx *gorm.DB) error {
    property, err := s.propertyRepo.FindByIDForUpdate(ctx, req.PropertyID, tx)
    // ... capacity check inside transaction with lock
})

// AFTER (broken):
// BUG A3: Check capacity WITHOUT locking property row
property, err := s.propertyRepo.FindByID(ctx, req.PropertyID)
if err != nil {
    return nil, err
}

// Race: two concurrent investments can both see space available
if property.TotalInvested+req.Amount > property.TargetAmount {
    return nil, apperrors.ErrPropertyFullyFunded
}

// Now start transaction for wallet only - property not locked during check!
err = s.db.Transaction(func(tx *gorm.DB) error {
    wallet, werr := s.walletRepo.FindByUserIDForUpdate(ctx, userID, tx)
    // ... rest
})
```

**Commit**:
```bash
git add internal/services/investment_service.go
git commit -m "BUG A3: Check property capacity without row lock (over-investment race)"
```

---

### BUG A4: Crypto Deposit Double Credit

**File**: `internal/services/crypto_service.go`

**Find** `creditConfirmedDeposit` around line 507:
```go
return s.db.Transaction(func(tx *gorm.DB) error {
    var current models.CryptoDeposit
    if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
        Where("id = ?", d.ID).
        First(&current).Error; err != nil {
        return err
    }
    if current.Status == models.CryptoDepositCredited || current.KoboCredited > 0 {
        return nil
    }
```

**Replace with**:
```go
// BUG A4: Check deposit status OUTSIDE transaction - creates race
var current models.CryptoDeposit
if err := s.db.Where("id = ?", d.ID).First(&current).Error; err != nil {
    return err
}
if current.Status == models.CryptoDepositCredited || current.KoboCredited > 0 {
    return nil // already credited
}

return s.db.Transaction(func(tx *gorm.DB) error {
    // No re-check inside tx - concurrent confirmations can both credit!
```

**Commit**:
```bash
git add internal/services/crypto_service.go
git commit -m "BUG A4: Move crypto deposit idempotency check outside transaction"
```

---

### BUG A5: Withdrawal Lock Not Released on Failure

**File**: `internal/services/wallet_service.go` or withdrawal webhook processor

**Find** where withdrawal failure is handled (look for status = "failed").

**Comment out** the `ReleaseFundsOnFailure` call:
```go
// BEFORE (correct):
if webhookStatus == "failed" {
    err := s.db.Transaction(func(tx *gorm.DB) error {
        s.walletRepo.UpdateTransactionStatus(ctx, transactionID, "failed")
        s.walletRepo.ReleaseFundsOnFailure(ctx, userID, amount, tx)
        return nil
    })
}

// AFTER (broken):
if webhookStatus == "failed" {
    err := s.db.Transaction(func(tx *gorm.DB) error {
        s.walletRepo.UpdateTransactionStatus(ctx, transactionID, "failed")
        // BUG A5: Commented out release - funds stay locked forever!
        // s.walletRepo.ReleaseFundsOnFailure(ctx, userID, amount, tx)
        return nil
    })
}
```

**Commit**:
```bash
git add internal/services/wallet_service.go
git commit -m "BUG A5: Don't release locked funds on withdrawal failure"
```

---

### BUG A6: Withdrawal Deadlock (Optional - requires specific setup)

**Skip this for now** - requires creating a specific deadlock scenario that may not exist in your current code.

---

## CATEGORY B: PERFORMANCE & QUERIES

### BUG B1: Property List N+1 Query

**File**: `internal/repositories/property_repository.go` or handler

**Find** `ListProperties` or similar method.

**Add N+1 pattern**:
```go
func (r *propertyRepository) ListProperties(ctx context.Context, limit, offset int) ([]models.Property, error) {
    var properties []models.Property
    
    // Load properties without preloading investments
    err := r.WithContext(ctx).
        // REMOVED: Preload("Investments") - creates N+1!
        Limit(limit).
        Offset(offset).
        Find(&properties).Error
    
    if err != nil {
        return nil, err
    }
    
    // BUG B1: Loop and query count for each property - N+1 problem!
    for i := range properties {
        var count int64
        r.db.Model(&models.Investment{}).
            Where("property_id = ?", properties[i].ID).
            Count(&count)
        // If you have this field, uncomment:
        // properties[i].InvestmentCount = int(count)
    }
    
    return properties, nil
}
```

**Commit**:
```bash
git add internal/repositories/property_repository.go
git commit -m "BUG B1: Introduce N+1 query in property listing"
```

---

### BUG B2: Missing Reference Index

**File**: `internal/models/wallet_transaction.go`

**Find**:
```go
type WalletTransaction struct {
    // ...
    Reference string `gorm:"type:varchar(100);uniqueIndex"`
}
```

**Change to**:
```go
type WalletTransaction struct {
    // ...
    // BUG B2: Removed uniqueIndex - queries on reference now do seq scan
    Reference string `gorm:"type:varchar(100)"`
}
```

**Commit**:
```bash
git add internal/models/wallet_transaction.go
git commit -m "BUG B2: Remove unique index on wallet_transactions.reference"
```

---

### BUG B3: Slow Transaction History Query

**File**: `internal/repositories/wallet_repository.go`

**Find** `ListTransactions` (around line 268):
```go
func (r *walletRepository) ListTransactions(ctx context.Context, userID uuid.UUID, txType, status string, limit, offset int) ([]models.WalletTransaction, int64, error) {
    q := r.WithContext(ctx).Model(&models.WalletTransaction{}).Where("user_id = ?", userID)
```

**Add inefficient filter at the START**:
```go
func (r *walletRepository) ListTransactions(ctx context.Context, userID uuid.UUID, txType, status string, limit, offset int) ([]models.WalletTransaction, int64, error) {
    q := r.WithContext(ctx).Model(&models.WalletTransaction{})
    
    // BUG B3: Use DATE() function on created_at - prevents index usage!
    // This forces a sequential scan instead of using the index
    q = q.Where("DATE(created_at) >= ?", time.Now().AddDate(0, -6, 0)) // last 6 months
    q = q.Where("user_id = ?", userID)
```

**Commit**:
```bash
git add internal/repositories/wallet_repository.go
git commit -m "BUG B3: Add DATE() function preventing index usage in transactions query"
```

---

### BUG B4: In-Memory Aggregation (Optional)

**Skip for now** - requires finding or creating a method that sums investments.

---

### BUG B5: Missing Partial Index (Optional)

**Skip for now** - this is a database migration issue, not code.

---

## CATEGORY C: MISSING FEATURES & EVENTS

### BUG C1: Missing Withdrawal Completion Event

**File**: Find where withdrawal status is updated to "completed"

**Search**:
```bash
grep -n "completed" internal/services/wallet_service.go | grep -i withdrawal
grep -n "UpdateTransactionStatus" internal/services/wallet_service.go
```

**Find** code like:
```go
err := s.db.Transaction(func(tx *gorm.DB) error {
    s.walletRepo.UpdateTransactionStatus(ctx, transactionID, "completed")
    s.walletRepo.ReleaseFundsOnSuccess(ctx, userID, amount, tx)
    
    // Create outbox event
    event := &models.OutboxEvent{
        EventType:     "withdrawal.completed",
        AggregateType: "withdrawal",
        AggregateID:   transactionID.String(),
        Payload:       payloadJSON,
    }
    return s.outboxRepo.CreateEvent(ctx, event, tx)
})
```

**Comment out** the outbox event creation:
```go
err := s.db.Transaction(func(tx *gorm.DB) error {
    s.walletRepo.UpdateTransactionStatus(ctx, transactionID, "completed")
    s.walletRepo.ReleaseFundsOnSuccess(ctx, userID, amount, tx)
    
    // BUG C1: Removed outbox event creation - notifications won't fire!
    // event := &models.OutboxEvent{ ... }
    // return s.outboxRepo.CreateEvent(ctx, event, tx)
    
    return nil
})
```

**Commit**:
```bash
git add internal/services/wallet_service.go
git commit -m "BUG C1: Remove outbox event for withdrawal completion"
```

---

### BUG C2: Missing Earnings Transfer Event

**File**: `internal/services/wallet_service.go`

**Find** `TransferEarnings` around line 580-630.

**At the end of the transaction**, remove or comment out outbox event creation:
```go
// BUG C2: No outbox event for earnings transfer
// event := &models.OutboxEvent{
//     EventType:     "earnings.transferred",
//     AggregateType: "wallet",
//     AggregateID:   wallet.ID.String(),
//     Payload:       payloadJSON,
// }
// s.outboxRepo.CreateEvent(ctx, event, tx)
```

**Commit**:
```bash
git add internal/services/wallet_service.go
git commit -m "BUG C2: Remove outbox event for earnings transfer"
```

---

### BUG C3: Missing Transaction Status Update

**File**: Withdrawal failure handler

**Find** where funds are released on failure, ensure status is NOT updated.

**If status update exists, comment it out**:
```go
// BUG C3: Don't update status to "failed"
// s.walletRepo.UpdateTransactionStatus(ctx, transactionID, "failed")
```

**Commit**:
```bash
git add internal/services/wallet_service.go
git commit -m "BUG C3: Don't update transaction status on withdrawal failure"
```

---

### BUG C4: LockFunds Not Idempotent

**File**: `internal/repositories/wallet_repository.go`

**Find** `LockFunds` method (around line 300):
```go
func (r *walletRepository) LockFunds(ctx context.Context, userID uuid.UUID, amount int64, tx *gorm.DB) error {
    // Lock the wallet row for update
    var wallet models.Wallet
    if err := tx.WithContext(ctx).
        Clauses(clause.Locking{Strength: "UPDATE"}).
        Where("user_id = ?", userID).
        First(&wallet).Error; err != nil {
        return fmt.Errorf("failed to lock wallet: %w", err)
    }

    // Check available balance (main_balance - locked_balance)
    availableBalance := wallet.MainBalance - wallet.LockedBalance
    if availableBalance < amount {
        return fmt.Errorf("insufficient available balance: have %d, need %d", availableBalance, amount)
    }

    // Increase locked_balance
    result := tx.WithContext(ctx).Model(&models.Wallet{}).
        Where("user_id = ?", userID).
        Update("locked_balance", gorm.Expr("locked_balance + ?", amount))
```

**Add comment at the top**:
```go
func (r *walletRepository) LockFunds(ctx context.Context, userID uuid.UUID, amount int64, tx *gorm.DB) error {
    // BUG C4: NOT IDEMPOTENT - calling twice with same amount locks 2x the amount
    // No check if this amount is already locked for a specific withdrawal reference
    
    // Lock the wallet row for update
    var wallet models.Wallet
    // ... rest of method unchanged
```

**Commit**:
```bash
git add internal/repositories/wallet_repository.go
git commit -m "BUG C4: LockFunds not idempotent (can double-lock on retry)"
```

---

## CATEGORY D: DATA INTEGRITY & VALIDATION

### BUG D1: Allow Negative Investment

**File**: `internal/services/investment_service.go`

**Find** `CreateInvestment` method beginning:
```go
func (s *investmentService) CreateInvestment(ctx context.Context, userID uuid.UUID, req *dto.CreateInvestmentRequest) (*dto.InvestmentResponse, error) {
    if req.Amount <= 0 {
        return nil, apperrors.ErrInvalidAmount
    }
```

**Comment out** the validation:
```go
func (s *investmentService) CreateInvestment(ctx context.Context, userID uuid.UUID, req *dto.CreateInvestmentRequest) (*dto.InvestmentResponse, error) {
    // BUG D1: Removed validation - can now invest negative amounts and GET PAID!
    // if req.Amount <= 0 {
    //     return nil, apperrors.ErrInvalidAmount
    // }
```

**Commit**:
```bash
git add internal/services/investment_service.go
git commit -m "BUG D1: Remove validation allowing negative investment amounts"
```

---

### BUG D2: Missing Minimum Withdrawal

**File**: `internal/services/wallet_service.go`

**Find** `InitiateWithdrawal` around line 550-570:
```go
// Check minimum withdrawal
if req.Amount < s.cfg.MinWithdrawalAmount {
    return nil, apperrors.NewMinimumWithdrawalError(s.cfg.MinWithdrawalAmount)
}
```

**Comment out**:
```go
// BUG D2: No minimum amount check - can withdraw tiny amounts where fees exceed withdrawal
// if req.Amount < s.cfg.MinWithdrawalAmount {
//     return nil, apperrors.NewMinimumWithdrawalError(s.cfg.MinWithdrawalAmount)
// }
```

**Commit**:
```bash
git add internal/services/wallet_service.go
git commit -m "BUG D2: Remove minimum withdrawal amount validation"
```

---

### BUG D3: Allow Investment in Inactive Properties

**File**: `internal/services/investment_service.go`

**Find** where property status is checked:
```go
if property.Status != "active" {
    return nil, apperrors.ErrPropertyNotActive
}
```

**Comment out**:
```go
// BUG D3: Removed status check - can invest in sold/archived properties!
// if property.Status != "active" {
//     return nil, apperrors.ErrPropertyNotActive
// }
```

**Commit**:
```bash
git add internal/services/investment_service.go
git commit -m "BUG D3: Remove property status validation in investment creation"
```

---

### BUG D4: Missing Balance Reconciliation

**Skip** - requires adding new functionality, not breaking existing.

---

### BUG D5: Allow Property Deletion with Investments

**Skip** - only relevant if property deletion exists.

---

## CATEGORY E: ERROR HANDLING & RELIABILITY

### BUG E1: Missing Nil Check

**File**: Any service using wallet

**Find** a place where wallet is used immediately after loading:
```go
wallet, err := s.walletRepo.FindByUserID(ctx, userID)
if err != nil {
    return nil, err
}
// Immediately use wallet
amount := wallet.MainBalance - req.Amount
```

**Remove the nil check if it exists**:
```go
wallet, err := s.walletRepo.FindByUserID(ctx, userID)
// BUG E1: If FindByUserID returns (nil, nil) or repository returns nil on not found, this panics!
// Removed explicit nil pointer check
// if wallet == nil {
//     return nil, apperrors.ErrWalletNotFound
// }
amount := wallet.MainBalance - req.Amount
```

**Note**: Only do this if safe to demonstrate - don't break your whole app.

**Commit**:
```bash
git add internal/services/wallet_service.go
git commit -m "BUG E1: Remove nil pointer check on wallet operations"
```

---

### BUG E2: Transaction Leak

**Find** manual transaction handling (not using `s.db.Transaction` wrapper):
```go
tx := s.db.Begin()

wallet, err := s.walletRepo.FindByUserIDForUpdate(ctx, userID, tx)
if err != nil {
    // MISSING tx.Rollback()!
    return nil, err
}

if wallet.MainBalance < amount {
    // MISSING tx.Rollback()!
    return nil, apperrors.ErrInsufficientFunds
}

// ... rest
tx.Commit()
```

**Add comment if you find this pattern**:
```go
// BUG E2: Missing tx.Rollback() on error paths - transaction leaks!
```

**Commit**:
```bash
git add <file>
git commit -m "BUG E2: Transaction leak in error handling paths"
```

---

### BUG E3: Missing Timeout on Bank API

**Find** external HTTP calls (bank API):
```go
func (s *withdrawalService) callBankAPI(userID uuid.UUID, amount int64) error {
    // REMOVED timeout
    // ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
    // defer cancel()
    
    // BUG E3: Uses context.Background() - no timeout, can hang forever!
    ctx := context.Background()
    
    resp, err := s.httpClient.Post(ctx, bankURL, payload)
    // If bank API hangs, this goroutine blocks forever
}
```

**Commit**:
```bash
git add <file>
git commit -m "BUG E3: Remove timeout from bank API calls (goroutine leak)"
```

---

## VERIFICATION

After introducing all bugs, verify the branch:

```bash
# Check all commits
git log --oneline | head -20

# Should see commits like:
# BUG D3: Remove property status validation
# BUG D2: Remove minimum withdrawal validation
# BUG D1: Remove negative investment validation
# ... etc

# Push the branch (optional, for backup)
git push -u origin training-baseline
```

---

## NEXT STEPS

1. Create Bruno collection for reproduction scripts
2. Create SQL verification queries
3. Choose first task to record (recommend A1)
4. Get the 40-45 minute narration script

