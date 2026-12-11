# Verify Backup Contents Script
# Usage: .\verify-backup.ps1 <backup-file>

param(
    [Parameter(Mandatory=$true)]
    [string]$BackupFile
)

if (-not (Test-Path $BackupFile)) {
    Write-Host "Error: Backup file not found: $BackupFile" -ForegroundColor Red
    exit 1
}

Write-Host "Verifying backup: $BackupFile" -ForegroundColor Cyan

# Create test database
Write-Host "Creating test database..." -ForegroundColor Yellow
podman exec propvest_postgres psql -U propvest -d postgres -c "DROP DATABASE IF EXISTS propvest_verify;" | Out-Null
podman exec propvest_postgres psql -U propvest -d postgres -c "CREATE DATABASE propvest_verify;" | Out-Null

# Copy backup to container
Write-Host "Copying backup to container..." -ForegroundColor Yellow
podman cp $BackupFile propvest_postgres:/tmp/verify.dump

# Restore backup
Write-Host "Restoring backup..." -ForegroundColor Yellow
podman exec propvest_postgres pg_restore -U propvest -d propvest_verify /tmp/verify.dump 2>&1 | Out-Null

# Verify data
Write-Host "`n=== VERIFICATION RESULTS ===" -ForegroundColor Cyan

# Count duplicate payments
$dupCount = podman exec propvest_postgres psql -U propvest -d propvest_verify -t -c "SELECT COUNT(*) FROM wallet_transactions WHERE reference LIKE '%-DUP';"
Write-Host "Duplicate payments found: $($dupCount.Trim())" -ForegroundColor Green

# Count total transactions
$totalCount = podman exec propvest_postgres psql -U propvest -d propvest_verify -t -c "SELECT COUNT(*) FROM wallet_transactions;"
Write-Host "Total wallet transactions: $($totalCount.Trim())" -ForegroundColor Green

# Count users
$userCount = podman exec propvest_postgres psql -U propvest -d propvest_verify -t -c "SELECT COUNT(*) FROM users;"
Write-Host "Total users: $($userCount.Trim())" -ForegroundColor Green

# Show sample duplicates
Write-Host "`nSample duplicate pairs:" -ForegroundColor Cyan
podman exec propvest_postgres psql -U propvest -d propvest_verify -c "SELECT reference, amount/10000.0 as amount_naira, created_at FROM wallet_transactions WHERE reference LIKE 'DEP-%' ORDER BY created_at LIMIT 6;"

# Cleanup
Write-Host "`nCleaning up..." -ForegroundColor Yellow
podman exec propvest_postgres psql -U propvest -d postgres -c "DROP DATABASE propvest_verify;" | Out-Null

Write-Host "`nVerification complete!" -ForegroundColor Green
