# Mac/OrbStack Quick Start Guide

## Prerequisites
- OrbStack installed and running
- Go installed (1.21+)
- Project cloned: `git clone <repo-url> ~/propvest-backend`

---

## 1. Start Infrastructure

```bash
cd ~/propvest-backend

# Start PostgreSQL, Redis, RabbitMQ
docker compose up -d postgres redis rabbitmq

# Verify containers are running
docker ps
```

---

## 2. Configure Environment

```bash
# Copy and edit environment file
cp .env.example .env.local

# Edit .env.local - ensure these settings:
# DATABASE_URL=postgres://propvest:password@localhost:5435/propvest
# REDIS_URL=redis://localhost:6380
# RABBITMQ_URL=amqp://propvest:password@localhost:5673/
```

---

## 3. Build and Run API

```bash
# Build the API
go build -o api ./cmd/api

# Run migrations (happens automatically on startup)
./api
```

**Expected output:**
```
time=... level=INFO msg="starting PropVest API" env=development
time=... level=INFO msg="Database connection established"
time=... level=INFO msg="HTTP server listening" addr=:8081
```

---

## 4. Reset Test Data

Open a new terminal:

```bash
cd ~/propvest-backend

# Clean previous test transactions
docker exec propvest_postgres psql -U propvest -d propvest -c \
  "DELETE FROM wallet_transactions WHERE reference = 'TEST-LOAD-001'; \
   UPDATE payments SET status = 'pending' WHERE reference = 'TEST-LOAD-001';"
```

**Expected output:**
```
DELETE 0  (or DELETE 1 if data exists)
UPDATE 1
```

---

## 5. Run Concurrency Test

```bash
# Run the test (API must be running)
go run test_concurrent_small.go
```

**BUGGY Version Output:**
```
Starting 100 concurrent requests
✓ True concurrency confirmed

Results:
- 1-5 requests returned 200 OK
- 95-99 requests returned 500 Internal Server Error  ← THE BUG
```

---

## 6. Verify Database

```bash
docker exec propvest_postgres psql -U propvest -d propvest -c \
  "SELECT COUNT(*) FROM wallet_transactions WHERE reference = 'TEST-LOAD-001';"
```

**Output:**
```
 count 
-------
     1
```

Only 1 transaction created, but 95+ errors occurred due to race condition with 100 concurrent requests.

---

## Troubleshooting

### "Cannot connect to database"
```bash
# Check containers
docker ps

# Restart if needed
docker compose restart postgres

# Check logs
docker logs propvest_postgres
```

### "Port already in use"
```bash
# Check what's using the port
lsof -i :8081

# Stop the process
kill -9 <PID>
```

### "Command not found: docker"
OrbStack uses `docker` command. If not available:
```bash
# Check OrbStack is running
# Open OrbStack app and ensure it's started
```

---

## Next Steps

See `MAC_VIDEO_GUIDE.md` for the full video recording workflow.
