# PropVest Backend - Quick Start Guide

## ✅ Your Crypto Deposit Fix is Applied!

The bug where Sepolia USDC deposits got stuck in `confirmed` status is now fixed.

---

## Commands You Need

```powershell
# Navigate to project
cd C:\Users\USER\go_projects\propvest-backend

# Start everything
.\start-dev.ps1

# Quick status check
.\status-quick.ps1

# Stop everything
.\stop-dev.ps1
```

---

## What's Running

After `.\start-dev.ps1`:

✅ **Postgres** - port 5435 (in Podman)  
✅ **Redis** - port 6379 (in Podman)  
✅ **RabbitMQ** - ports 5672, 15672 (in Podman)  
✅ **API** - port 8081 (Windows process with FIX)  
✅ **Worker** - (Windows process with FIX)

---

## Access Points

- **API**: http://localhost:8081
- **API Health**: http://localhost:8081/health
- **RabbitMQ Admin**: http://localhost:15672 (guest/guest)

---

## Test the Fix

1. **New deposits**: Send Sepolia USDC → wait ~90s → click "Check again" → should show `credited`
2. **Stuck deposits**: Any deposits in `confirmed` status will auto-process within 30s

---

## Common Tasks

```powershell
# Check if services are running
.\status-quick.ps1

# View API process
Get-Process -Name api

# View Worker process  
Get-Process -Name worker

# Test API
Invoke-WebRequest http://localhost:8081/health -UseBasicParsing

# View database logs
podman logs propvest_postgres

# Restart just API/Worker (keep databases running)
Get-Process -Name api,worker | Stop-Process -Force
$env:DATABASE_URL="postgres://propvest:password@localhost:5435/propvest?sslmode=disable"
$env:REDIS_URL="redis://localhost:6379/0"
$env:RABBITMQ_URL="amqp://propvest:password@localhost:5672/"
Start-Process .\api.exe -NoNewWindow
Start-Process .\worker.exe -NoNewWindow
```

---

## Why Not `podman compose up -d`?

It doesn't work because:
- Tries to compile Go inside container
- Runs out of memory
- Takes 10+ minutes if it works

**This setup is faster**: Databases in Podman, API/Worker run locally on Windows.

---

## After Computer Restart

Podman doesn't auto-start:

```powershell
podman machine start
.\start-dev.ps1
```

---

## Troubleshooting

**Podman machine not running:**
```powershell
podman machine start
```

**API won't start:**
```powershell
# Check databases are running
.\status-quick.ps1

# Check if port 8081 is in use
Get-NetTCPConnection -LocalPort 8081 -ErrorAction SilentlyContinue
```

**Need to rebuild with code changes:**
```powershell
# Rebuild binaries
go build -o api.exe ./cmd/api
go build -o worker.exe ./cmd/worker

# Restart services
.\stop-dev.ps1
.\start-dev.ps1
```

---

## Files Created

- `start-dev.ps1` - Start all services
- `stop-dev.ps1` - Stop all services
- `status-quick.ps1` - Quick status check
- `docker-compose.dev.yml` - Databases only (no building)
- `DEV-COMMANDS.md` - Full documentation
- `QUICK-START.md` - This file

---

## The Fix Applied

**File**: `internal/repositories/crypto_repository.go`

**Before:**
```go
Where("status = ?", models.CryptoDepositPending)
```

**After:**
```go
Where("status IN ?", []string{models.CryptoDepositPending, models.CryptoDepositConfirmed})
```

Now the worker can see and retry deposits that are stuck in `confirmed` status!

---

**You're all set! Run `.\start-dev.ps1` to begin testing.**
