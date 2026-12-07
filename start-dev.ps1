# PropVest Backend Development Startup Script
# Starts databases in Podman and API/Worker locally with crypto fix

$ErrorActionPreference = "Stop"
$WorkDir = "C:\Users\USER\go_projects\propvest-backend"

Write-Host "=== PropVest Backend Startup ===" -ForegroundColor Cyan
Write-Host ""

# Check if Podman is running
Write-Host "Checking Podman..." -ForegroundColor Yellow
try {
    podman ps | Out-Null
    Write-Host "[OK] Podman is running" -ForegroundColor Green
} catch {
    Write-Host "[STARTING] Podman machine..." -ForegroundColor Red
    podman machine start
    Start-Sleep -Seconds 5
}

Write-Host ""
Write-Host "Starting databases..." -ForegroundColor Yellow
Set-Location $WorkDir
podman compose -f docker-compose.dev.yml up -d

Write-Host ""
Write-Host "Waiting for databases to be healthy..." -ForegroundColor Yellow
Start-Sleep -Seconds 10

Write-Host ""
Write-Host "Starting API and Worker with crypto fix..." -ForegroundColor Yellow

# Set environment variables
$env:DATABASE_URL = "postgres://propvest:password@localhost:5435/propvest?sslmode=disable"
$env:REDIS_URL = "redis://localhost:6379/0"
$env:RABBITMQ_URL = "amqp://propvest:password@localhost:5672/"

# Stop any existing instances
Get-Process -Name api,worker -ErrorAction SilentlyContinue | Stop-Process -Force -ErrorAction SilentlyContinue

# Start API and Worker
Start-Process -FilePath "$WorkDir\api.exe" -WorkingDirectory $WorkDir -NoNewWindow
Start-Sleep -Seconds 2
Start-Process -FilePath "$WorkDir\worker.exe" -WorkingDirectory $WorkDir -NoNewWindow

Write-Host ""
Write-Host "Waiting for services to start..." -ForegroundColor Yellow
Start-Sleep -Seconds 5

# Check process status
Write-Host ""
Write-Host "Application Status:" -ForegroundColor Cyan
Get-Process -Name api,worker -ErrorAction SilentlyContinue | Select-Object ProcessName, Id, StartTime, @{Name="MemoryMB";Expression={[math]::Round($_.WorkingSet/1MB,2)}}

# Test API health
Write-Host ""
Write-Host "Testing API..." -ForegroundColor Yellow
try {
    $response = Invoke-WebRequest -Uri "http://localhost:8081/health" -UseBasicParsing -TimeoutSec 5
    if ($response.StatusCode -eq 200) {
        Write-Host "[OK] API is healthy" -ForegroundColor Green
    }
} catch {
    Write-Host "[FAIL] API health check failed" -ForegroundColor Red
}

Write-Host ""
Write-Host "=== All Services Started ===" -ForegroundColor Green
Write-Host ""
Write-Host "API:               http://localhost:8081" -ForegroundColor Cyan
Write-Host "RabbitMQ Admin:    http://localhost:15672 (guest/guest)" -ForegroundColor Cyan
Write-Host "Postgres:          localhost:5435" -ForegroundColor Cyan
Write-Host "Redis:             localhost:6379" -ForegroundColor Cyan
Write-Host ""
Write-Host "To stop services, run: .\stop-dev.ps1" -ForegroundColor Yellow
Write-Host ""
