# Quick Status Check

Write-Host "=== PropVest Backend Status ===" -ForegroundColor Cyan
Write-Host ""

# Check processes
Write-Host "Processes:" -ForegroundColor Yellow
$procs = Get-Process -Name api,worker -ErrorAction SilentlyContinue
if ($procs) {
    $procs | Format-Table ProcessName, Id, @{Name="MemoryMB";Expression={[math]::Round($_.WorkingSet/1MB,2)}} -AutoSize
} else {
    Write-Host "  API and Worker are NOT running" -ForegroundColor Red
}

# Check API
Write-Host "API Health:" -ForegroundColor Yellow
try {
    $response = Invoke-WebRequest -Uri "http://localhost:8081/health" -UseBasicParsing -TimeoutSec 3
    if ($response.StatusCode -eq 200) {
        Write-Host "  OK - API is healthy" -ForegroundColor Green
    }
} catch {
    Write-Host "  FAIL - API not responding" -ForegroundColor Red
}

Write-Host ""
