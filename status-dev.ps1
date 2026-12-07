# PropVest Backend Status Check Script

Write-Host "=== PropVest Backend Status ===" -ForegroundColor Cyan
Write-Host ""

Write-Host "Application (Windows):" -ForegroundColor Yellow
$processes = Get-Process -Name api,worker -ErrorAction SilentlyContinue
if ($processes) {
    $processes | Select-Object ProcessName, Id, StartTime, @{Name="MemoryMB";Expression={[math]::Round($_.WorkingSet/1MB,2)}}
} else {
    Write-Host "No API or Worker processes running" -ForegroundColor Red
}

Write-Host ""
Write-Host "API Health Check:" -ForegroundColor Yellow
try {
    $response = Invoke-WebRequest -Uri "http://localhost:8081/health" -UseBasicParsing -TimeoutSec 5
    if ($response.StatusCode -eq 200) {
        Write-Host "API is healthy" -ForegroundColor Green
    }
} catch {
    Write-Host "API is not responding" -ForegroundColor Red
}

Write-Host ""
Write-Host "Port Connectivity:" -ForegroundColor Yellow
Write-Host "  Postgres 5435: " -NoNewline
if ((Test-NetConnection localhost -Port 5435 -WarningAction SilentlyContinue).TcpTestSucceeded) { Write-Host "OK" -ForegroundColor Green } else { Write-Host "FAIL" -ForegroundColor Red }
Write-Host "  Redis 6379:    " -NoNewline
if ((Test-NetConnection localhost -Port 6379 -WarningAction SilentlyContinue).TcpTestSucceeded) { Write-Host "OK" -ForegroundColor Green } else { Write-Host "FAIL" -ForegroundColor Red }
Write-Host "  RabbitMQ 5672: " -NoNewline
if ((Test-NetConnection localhost -Port 5672 -WarningAction SilentlyContinue).TcpTestSucceeded) { Write-Host "OK" -ForegroundColor Green } else { Write-Host "FAIL" -ForegroundColor Red }
Write-Host "  API 8081:      " -NoNewline
if ((Test-NetConnection localhost -Port 8081 -WarningAction SilentlyContinue).TcpTestSucceeded) { Write-Host "OK" -ForegroundColor Green } else { Write-Host "FAIL" -ForegroundColor Red }

Write-Host ""
