# PropVest Backend Development Stop Script

$WorkDir = "C:\Users\USER\go_projects\propvest-backend"

Write-Host "=== Stopping PropVest Backend ===" -ForegroundColor Cyan
Write-Host ""

Write-Host "Stopping API and Worker..." -ForegroundColor Yellow
Get-Process -Name api,worker -ErrorAction SilentlyContinue | Stop-Process -Force
Write-Host "✓ Application stopped" -ForegroundColor Green

Write-Host ""
Write-Host "Stopping databases..." -ForegroundColor Yellow
Set-Location $WorkDir
podman compose -f docker-compose.dev.yml down
Write-Host "✓ Databases stopped" -ForegroundColor Green

Write-Host ""
Write-Host "=== All Services Stopped ===" -ForegroundColor Green
Write-Host ""
