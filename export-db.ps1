# Quick Database Export Script
# Usage: .\export-db.ps1

$timestamp = Get-Date -Format "yyyy-MM-dd_HHmmss"
$backupFile = "propvest_backup_$timestamp.dump"

Write-Host "Creating backup: $backupFile" -ForegroundColor Cyan

# Create backup inside container
podman exec propvest_postgres pg_dump -U propvest -d propvest -F c -f /tmp/backup.dump

# Copy to local machine
podman cp propvest_postgres:/tmp/backup.dump .\$backupFile

# Check result
if (Test-Path $backupFile) {
    $size = (Get-Item $backupFile).Length / 1KB
    $sizeRounded = [math]::Round($size, 2)
    Write-Host "Backup created successfully: $backupFile ($sizeRounded KB)" -ForegroundColor Green
} else {
    Write-Host "Backup failed" -ForegroundColor Red
}
