# Switch between BUGGY and FIXED versions of wallet_service.go
# Usage: .\switch-version.ps1 bug    (use buggy version)
#        .\switch-version.ps1 fix    (use fixed version)

param(
    [Parameter(Mandatory=$true)]
    [ValidateSet("bug", "fix")]
    [string]$Version
)

$servicePath = "internal\services\wallet_service.go"
$buggyBackup = "internal\services\wallet_service_BUGGY_BACKUP.go"
$fixedBackup = "internal\services\wallet_service_FIXED_BACKUP.go"

# First time setup - create backups if they don't exist
if (-not (Test-Path $buggyBackup)) {
    Write-Host "Creating buggy version backup..." -ForegroundColor Yellow
    # Get the original from git
    git show HEAD:$servicePath > $buggyBackup
    Write-Host "[SUCCESS] Buggy version backed up to $buggyBackup" -ForegroundColor Green
}

if (-not (Test-Path $fixedBackup)) {
    Write-Host "ERROR: Fixed version backup not found!" -ForegroundColor Red
    Write-Host "Please ensure wallet_service_FIXED.go exists first." -ForegroundColor Yellow
    exit 1
}

# Switch to requested version
if ($Version -eq "bug") {
    Write-Host "`nSwitching to BUGGY version..." -ForegroundColor Red
    Copy-Item $buggyBackup $servicePath -Force
    Write-Host "[SUCCESS] Now using BUGGY version (race condition present)" -ForegroundColor Red
    Write-Host "  - Duplicate check runs OUTSIDE transaction" -ForegroundColor Yellow
    Write-Host "  - Multiple concurrent requests will create duplicates" -ForegroundColor Yellow
} else {
    Write-Host "`nSwitching to FIXED version..." -ForegroundColor Green
    Copy-Item $fixedBackup $servicePath -Force
    Write-Host "[SUCCESS] Now using FIXED version (race condition prevented)" -ForegroundColor Green
    Write-Host "  - Duplicate check runs INSIDE transaction" -ForegroundColor Yellow
    Write-Host "  - Only ONE transaction created regardless of concurrency" -ForegroundColor Yellow
}

Write-Host "`nNext steps:" -ForegroundColor Cyan
Write-Host "  1. Rebuild: go build -o api.exe ./cmd/api" -ForegroundColor White
Write-Host "  2. Restart API: .\api.exe" -ForegroundColor White
Write-Host "  3. Run test: go run test_concurrent.go" -ForegroundColor White
