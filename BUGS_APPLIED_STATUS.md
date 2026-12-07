# Bug Application Status

## ✅ APPLIED (2 bugs)

### Category A: Concurrency
1. **A1 - Payment Idempotency Race** ✅ COMMITTED
   - File: `internal/services/wallet_service.go`
   - Moved `TransactionExists` check outside transaction
   - Ready to demonstrate

2. **A2 - Earnings Transfer Negative Balance** ✅ COMMITTED  
   - File: `internal/services/wallet_service.go`
   - Removed `FindByUserIDForUpdate` lock
   - Ready to demonstrate

## 📋 TO APPLY MANUALLY

The following bugs need to be applied manually. Instructions in `INTRODUCE_ALL_BUGS.md`:

### High Priority (Good for first tasks)
- **A5 - Withdrawal Lock Not Released** - Comment out `ReleaseFundsOnFailure`
- **B2 - Missing Reference Index** - Remove `uniqueIndex` from `Reference` field in `internal/models/wallet.go`
- **D1 - Negative Investment** - Comment out amount validation in `investment_service.go`
- **D2 - Minimum Withdrawal** - Comment out minimum check in `wallet_service.go`

### Medium Priority
- **A3 - Property Over-Investment** - Remove property lock in `investment_service.go`
- **A4 - Crypto Double Credit** - Move check outside transaction in `crypto_service.go`
- **B1 - Property N+1** - Add loop in `property_repository.go`
- **B3 - Slow Query** - Add DATE() function in `wallet_repository.go`
- **C1/C2 - Missing Events** - Comment out outbox event creation
- **C4 - LockFunds Idempotency** - Add comment in `wallet_repository.go`
- **D3 - Inactive Properties** - Comment out status check

## 🎯 RECOMMENDATION

**For your first 3-5 tasks, you only need:**
1. ✅ A1 (already applied)
2. ✅ A2 (already applied)  
3. A5 (easy to apply - one comment)
4. D1 (easy to apply - one comment)
5. D2 (easy to apply - one comment)

**Apply these 3 more bugs now:**

### Quick Apply Commands

```powershell
# BUG A5 - Find and comment out ReleaseFundsOnFailure
# Search for it first:
Get-Content "internal\services\wallet_service.go" | Select-String "ReleaseFundsOnFailure" -Context 3,3

# BUG D1 - Comment out negative investment check
# Search for it:
Get-Content "internal\services\investment_service.go" | Select-String "req.Amount <= 0" -Context 2,5

# BUG D2 - Comment out minimum withdrawal
# Search for it:
Get-Content "internal\services\wallet_service.go" | Select-String "MinWithdrawalAmount" -Context 2,5
```

## 📊 Current Status

- **Applied**: 2 bugs (A1, A2)
- **Ready to record**: 2 tasks immediately
- **Recommended next**: Apply 3 more (A5, D1, D2) for 5 total tasks

This gives you enough independent tasks to record your first week of submissions!

## Next Steps

1. Apply 3 more bugs (A5, D1, D2) - should take 15 minutes
2. Create Bruno collection for testing
3. Create SQL verification queries  
4. Get narration script for Task A1 (Payment Idempotency)
5. Record your first task!

