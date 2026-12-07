# PowerShell Script to Apply Remaining Bugs
# Run this in the propvest-backend directory

Write-Host "=== Applying Remaining Bugs to training-baseline ===" -ForegroundColor Cyan

# BUG B1: Property N+1 Query
Write-Host "`nBUG B1: Adding N+1 query to property listing..." -ForegroundColor Yellow
Write-Host "MANUAL ACTION REQUIRED:" -ForegroundColor Red
Write-Host "1. Open internal/repositories/property_repository.go"
Write-Host "2. Find ListProperties method"
Write-Host "3. Remove Preload() if it exists"
Write-Host "4. Add this after Find():"
Write-Host @"
    // BUG B1: Loop and query count for each property - N+1 problem!
    for i := range properties {
        var count int64
        r.db.Model(&models.Investment{}).
            Where("property_id = ?", properties[i].ID).
            Count(&count)
    }
"@
Write-Host "5. Then run: git add internal/repositories/property_repository.go"
Write-Host "6. Then run: git commit -m 'BUG B1: Introduce N+1 query in property listing'"
Read-Host "Press Enter when done with B1"

# BUG B2: Remove unique index
Write-Host "`nBUG B2: Removing uniqueIndex from Reference field..." -ForegroundColor Yellow
$walletTxModel = "internal\models\wallet_transaction.go"
if (Test-Path $walletTxModel) {
    $content = Get-Content $walletTxModel -Raw
    $content = $content -replace '(Reference\s+string\s+`gorm:"[^"]*);uniqueIndex([^"]*")`', '$1$2`'
    $content = $content -replace '(Reference\s+string\s+`gorm:")uniqueIndex([^"]*")`', '$1$2`'
    Set-Content $walletTxModel $content -NoNewline
    
    # Add comment
    $lines = Get-Content $walletTxModel
    for ($i = 0; $i -lt $lines.Length; $i++) {
        if ($lines[$i] -match '^\s*Reference\s+string') {
            $indent = $lines[$i] -replace '^(\s*).*', '$1'
            $lines = $lines[0..($i-1)] + "$indent// BUG B2: Removed uniqueIndex - queries on reference now do seq scan" + $lines[$i..$lines.Length]
            break
        }
    }
    $lines | Set-Content $walletTxModel
    
    git add $walletTxModel
    git commit -m "BUG B2: Remove unique index on wallet_transactions.reference"
    Write-Host "✓ Bug B2 applied" -ForegroundColor Green
} else {
    Write-Host "⚠ File not found: $walletTxModel" -ForegroundColor Red
}

# BUG B3: Slow query with DATE() function
Write-Host "`nBUG B3: Adding inefficient DATE() filter..." -ForegroundColor Yellow
$walletRepo = "internal\repositories\wallet_repository.go"
if (Test-Path $walletRepo) {
    $content = Get-Content $walletRepo -Raw
    
    # Find ListTransactions and add the DATE filter
    $pattern = '(func \([^)]+\) ListTransactions[^{]+\{[^}]*\n\s*q := [^.]+\.WithContext[^.]+\.Model[^.]+\.)'
    $replacement = '$1' + "`n`t`n`t// BUG B3: Use DATE() function on created_at - prevents index usage!`n`tq = q.Where(`"DATE(created_at) >= ?`", time.Now().AddDate(0, -6, 0))`n`t"
    
    if ($content -match $pattern) {
        $content = $content -replace $pattern, $replacement
        Set-Content $walletRepo $content -NoNewline
        
        git add $walletRepo
        git commit -m "BUG B3: Add DATE() function preventing index usage in transactions query"
        Write-Host "✓ Bug B3 applied" -ForegroundColor Green
    } else {
        Write-Host "⚠ Pattern not found in $walletRepo" -ForegroundColor Red
        Write-Host "MANUAL ACTION REQUIRED:" -ForegroundColor Red
        Write-Host "1. Open $walletRepo"
        Write-Host "2. Find ListTransactions method"
        Write-Host "3. Add after the first q := line:"
        Write-Host "   q = q.Where(`"DATE(created_at) >= ?`", time.Now().AddDate(0, -6, 0))"
        Read-Host "Press Enter when done with B3"
    }
} else {
    Write-Host "⚠ File not found: $walletRepo" -ForegroundColor Red
}

# BUG D1: Remove negative investment validation
Write-Host "`nBUG D1: Removing negative investment validation..." -ForegroundColor Yellow
$investmentSvc = "internal\services\investment_service.go"
if (Test-Path $investmentSvc) {
    $content = Get-Content $investmentSvc -Raw
    
    # Comment out the amount validation
    $content = $content -replace '(\s+)(if req\.Amount <= 0 \{[^}]+\})', '$1// BUG D1: Removed validation - can now invest negative amounts and GET PAID!$1// $2'
    
    Set-Content $investmentSvc $content -NoNewline
    
    git add $investmentSvc
    git commit -m "BUG D1: Remove validation allowing negative investment amounts"
    Write-Host "✓ Bug D1 applied" -ForegroundColor Green
} else {
    Write-Host "⚠ File not found: $investmentSvc" -ForegroundColor Red
}

# BUG D2: Remove minimum withdrawal validation
Write-Host "`nBUG D2: Removing minimum withdrawal validation..." -ForegroundColor Yellow
$walletSvc = "internal\services\wallet_service.go"
if (Test-Path $walletSvc) {
    $content = Get-Content $walletSvc -Raw
    
    # Comment out min withdrawal check
    $pattern = '(\s+)(// Check minimum withdrawal\s+if req\.Amount < s\.cfg\.MinWithdrawalAmount \{[^}]+\})'
    $replacement = '$1// BUG D2: No minimum amount check - can withdraw tiny amounts where fees exceed withdrawal$1// $2'
    
    $content = $content -replace $pattern, $replacement
    
    Set-Content $walletSvc $content -NoNewline
    
    git add $walletSvc
    git commit -m "BUG D2: Remove minimum withdrawal amount validation"
    Write-Host "✓ Bug D2 applied" -ForegroundColor Green
} else {
    Write-Host "⚠ File not found: $walletSvc" -ForegroundColor Red
}

# BUG D3: Remove property status validation
Write-Host "`nBUG D3: Removing property status validation..." -ForegroundColor Yellow
if (Test-Path $investmentSvc) {
    $content = Get-Content $investmentSvc -Raw
    
    # Comment out status check
    $pattern = '(\s+)(if property\.Status != "active" \{[^}]+\})'
    $replacement = '$1// BUG D3: Removed status check - can invest in sold/archived properties!$1// $2'
    
    $content = $content -replace $pattern, $replacement
    
    Set-Content $investmentSvc $content -NoNewline
    
    git add $investmentSvc
    git commit -m "BUG D3: Remove property status validation in investment creation"
    Write-Host "✓ Bug D3 applied" -ForegroundColor Green
} else {
    Write-Host "⚠ File not found: $investmentSvc" -ForegroundColor Red
}

# BUG C4: Document LockFunds not idempotent
Write-Host "`nBUG C4: Adding comment about LockFunds not being idempotent..." -ForegroundColor Yellow
if (Test-Path $walletRepo) {
    $content = Get-Content $walletRepo -Raw
    
    # Add comment at top of LockFunds
    $pattern = '(func \([^)]+\) LockFunds[^{]+\{)'
    $replacement = '$1' + "`n`t// BUG C4: NOT IDEMPOTENT - calling twice with same amount locks 2x the amount`n`t// No check if this amount is already locked for a specific withdrawal reference`n"
    
    $content = $content -replace $pattern, $replacement
    
    Set-Content $walletRepo $content -NoNewline
    
    git add $walletRepo
    git commit -m "BUG C4: LockFunds not idempotent (can double-lock on retry)"
    Write-Host "✓ Bug C4 applied" -ForegroundColor Green
} else {
    Write-Host "⚠ File not found: $walletRepo" -ForegroundColor Red
}

Write-Host "`n=== Summary ===" -ForegroundColor Cyan
Write-Host "Applied bugs automatically where possible."
Write-Host "Some bugs require manual intervention (marked with ⚠)"
Write-Host "`nCheck status:"
git log --oneline --graph --decorate -10

Write-Host "`n✓ Done! You now have a broken baseline with multiple independent bugs." -ForegroundColor Green
Write-Host "Next steps:"
Write-Host "1. Review the commit log"
Write-Host "2. Create Bruno collection for testing"
Write-Host "3. Choose first task to record (recommend A1 - Payment Idempotency)"
