# PropVest Backend - Development Commands

## Why `podman compose up -d` doesn't work

The full `podman compose up -d` tries to build the Go backend inside the container, which:
- Takes 10+ minutes downloading Go modules
- Runs out of memory during compilation
- Fails or hangs

**Solution:** Run databases in Podman, API/Worker locally on Windows (much faster!)

---

## Quick Start

```powershell
cd C:\Users\USER\go_projects\propvest-backend

# Start everything (databases + API + Worker)
.\start-dev.ps1

# Check status
.\status-dev.ps1

# Stop everything
.\stop-dev.ps1
```

---

## Manual Commands

### Start Services

```powershell
cd C:\Users\USER\go_projects\propvest-backend

# 1. Start databases only (Podman)
podman compose -f docker-compose.dev.yml up -d

# 2. Start API and Worker (Windows) with crypto fix
$env:DATABASE_URL="postgres://propvest:password@localhost:5435/propvest?sslmode=disable"
$env:REDIS_URL="redis://localhost:6379/0"
$env:RABBITMQ_URL="amqp://propvest:password@localhost:5672/"
Start-Process -FilePath ".\api.exe" -NoNewWindow
Start-Process -FilePath ".\worker.exe" -NoNewWindow
```

### Stop Services

```powershell
# Stop API and Worker
Get-Process -Name api,worker | Stop-Process -Force

# Stop databases
podman compose -f docker-compose.dev.yml down
```

### Check Status

```powershell
# Quick status
.\status-dev.ps1

# Or check manually:
Get-Process -Name api,worker
Invoke-WebRequest http://localhost:8081/health -UseBasicParsing
```

---

## Inspect Services

### Check Logs

```powershell
# Database logs
podman logs propvest_postgres
podman logs propvest_redis
podman logs propvest_rabbitmq

# Follow logs (Ctrl+C to stop)
podman logs -f propvest_postgres

# API/Worker logs: visible in their console windows
```

### Check Database Containers

```powershell
# List running containers
podman ps

# Check specific container
podman ps | Select-String "postgres"

# Container details
podman inspect propvest_postgres
```

### Test Connections

```powershell
# Test API
Invoke-WebRequest http://localhost:8081/health -UseBasicParsing

# Test ports
Test-NetConnection localhost -Port 5435  # Postgres
Test-NetConnection localhost -Port 6379  # Redis
Test-NetConnection localhost -Port 5672  # RabbitMQ
Test-NetConnection localhost -Port 8081  # API
```

### Access Services

- **API**: http://localhost:8081
- **API Health**: http://localhost:8081/health
- **RabbitMQ Management**: http://localhost:15672 (guest/guest)
- **Postgres**: `localhost:5435` (user: propvest, password: password, db: propvest)
- **Redis**: `localhost:6379`

---

## Crypto Deposit Fix Applied

The fix is in `internal/repositories/crypto_repository.go`:
- **Before**: Only fetched deposits with `status = 'pending'`
- **After**: Fetches deposits with `status IN ('pending', 'confirmed')`

This ensures the worker can retry crediting deposits that reached confirmation but failed to credit initially.

### Verify Fix is Working

1. **Check worker is running**: Look for console window showing crypto watcher logs
2. **Watch for crypto processing**: Worker logs `crypto watcher: scan complete` every 30s
3. **Test deposit**: Send Sepolia USDC → wait 90s → click "Check again" → should show `credited`
4. **Check stuck deposits**: Any deposits in `confirmed` status will be processed within 30s

---

## Troubleshooting

### Podman machine not running

```powershell
podman machine start
```

### Databases won't start

```powershell
# Restart Podman
podman machine stop
podman machine start

# Then start databases
podman compose -f docker-compose.dev.yml up -d
```

### API/Worker crash on startup

Check they can connect to databases:
```powershell
# Verify databases are running
Test-NetConnection localhost -Port 5435

# Check environment variables are set
$env:DATABASE_URL
```

### Port already in use

```powershell
# Find what's using the port
Get-NetTCPConnection -LocalPort 8081 | Select-Object OwningProcess
Get-Process -Id <process_id>

# Kill it
Stop-Process -Id <process_id> -Force
```

---

## After System Restart

Podman machine doesn't auto-start. Run:

```powershell
podman machine start
.\start-dev.ps1
```

---

## Production Deployment

For production, you'll want to build the Docker images properly on a machine with more memory, or use CI/CD to build them.

This dev setup is optimized for fast local development with the crypto fix applied.
