# Quick Test Script - Compare Buggy vs Fixed Code

Write-Host "=== Duplicate Payment Race Condition Test ===" -ForegroundColor Cyan
Write-Host "This script tests both BUGGY and FIXED versions`n" -ForegroundColor Cyan

# Clean up any existing transactions with TEST reference
Write-Host "Cleaning up previous test data..." -ForegroundColor Yellow
podman exec propvest_postgres psql -U propvest -d propvest -c "DELETE FROM wallet_transactions WHERE reference LIKE 'TEST-LOAD-%';" | Out-Null

# Test 1: WITH THE BUG
Write-Host "`n========================================" -ForegroundColor Red
Write-Host "TEST 1: RUNNING WITH BUG (Original Code)" -ForegroundColor Red
Write-Host "========================================" -ForegroundColor Red

# Make sure we're using the buggy version
git checkout internal\services\wallet_service.go 2>&1 | Out-Null

# Build
Write-Host "Building buggy version..." -ForegroundColor Yellow
go build -o api.exe ./cmd/api 2>&1 | Out-Null

# Start API in background
Write-Host "Starting API..." -ForegroundColor Yellow
$buggyApi = Start-Process -FilePath ".\api.exe" -PassThru -WindowStyle Hidden
Start-Sleep -Seconds 5

# Run test
Write-Host "Running 100 concurrent requests..." -ForegroundColor Yellow
go run test_concurrent.go

# Check database
Write-Host "`nChecking database..." -ForegroundColor Yellow
$buggyCount = podman exec propvest_postgres psql -U propvest -d propvest -t -c "SELECT COUNT(*) FROM wallet_transactions WHERE reference LIKE 'TEST-LOAD-%';"
Write-Host "Transactions created: $($buggyCount.Trim())" -ForegroundColor $(if ($buggyCount.Trim() -gt 1) { "Red" } else { "Green" })

# Stop API
Stop-Process -Id $buggyApi.Id -Force 2>&1 | Out-Null
Start-Sleep -Seconds 2

# Clean up test data
podman exec propvest_postgres psql -U propvest -d propvest -c "DELETE FROM wallet_transactions WHERE reference LIKE 'TEST-LOAD-%';" | Out-Null

# Test 2: WITH THE FIX
Write-Host "`n========================================" -ForegroundColor Green
Write-Host "TEST 2: RUNNING WITH FIX (Corrected Code)" -ForegroundColor Green
Write-Host "========================================" -ForegroundColor Green

# Apply the fix
Write-Host "Applying fix..." -ForegroundColor Yellow
Copy-Item internal\services\wallet_service_FIXED.go internal\services\wallet_service.go -Force

# Build
Write-Host "Building fixed version..." -ForegroundColor Yellow
go build -o api.exe ./cmd/api 2>&1 | Out-Null

# Start API
Write-Host "Starting API..." -ForegroundColor Yellow
$fixedApi = Start-Process -FilePath ".\api.exe" -PassThru -WindowStyle Hidden
Start-Sleep -Seconds 5

# Run test
Write-Host "Running 100 concurrent requests..." -ForegroundColor Yellow
go run test_concurrent.go

# Check database
Write-Host "`nChecking database..." -ForegroundColor Yellow
$fixedCount = podman exec propvest_postgres psql -U propvest -d propvest -t -c "SELECT COUNT(*) FROM wallet_transactions WHERE reference LIKE 'TEST-LOAD-%';"
Write-Host "Transactions created: $($fixedCount.Trim())" -ForegroundColor $(if ($fixedCount.Trim() -eq 1) { "Green" } else { "Red" })

# Stop API
Stop-Process -Id $fixedApi.Id -Force 2>&1 | Out-Null

# Restore original buggy version
Write-Host "`nRestoring original version..." -ForegroundColor Yellow
git checkout internal\services\wallet_service.go 2>&1 | Out-Null

# Summary
Write-Host "`n========================================" -ForegroundColor Cyan
Write-Host "SUMMARY" -ForegroundColor Cyan
Write-Host "========================================" -ForegroundColor Cyan
Write-Host "With BUG:  $($buggyCount.Trim()) transactions created" -ForegroundColor Red
Write-Host "With FIX:  $($fixedCount.Trim()) transaction created" -ForegroundColor Green

if ($fixedCount.Trim() -eq "1") {
    Write-Host "`n[SUCCESS] FIX VERIFIED! Race condition eliminated." -ForegroundColor Green
} else {
    Write-Host "`n[FAILED] Fix did not work as expected" -ForegroundColor Red
}

Write-Host "`nTest complete! Original buggy version restored." -ForegroundColor Cyan
