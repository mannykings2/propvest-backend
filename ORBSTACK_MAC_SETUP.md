# PropVest Backend Setup on OrbStack (Mac)

This guide explains how to set up and run the PropVest backend on a Mac using OrbStack.

## Overview

OrbStack is a lightweight, fast alternative to Docker Desktop for Mac. This setup runs:
- **Infrastructure** (Postgres, Redis, RabbitMQ): In Docker containers via OrbStack
- **API & Worker**: Directly on your Mac using `go run`

This approach is faster for development since you can quickly restart the Go application without rebuilding Docker images.

---

## Prerequisites

Install the required tools:

```bash
# Install OrbStack (replaces Docker Desktop)
brew install orbstack

# Install Go
brew install go

# Install golang-migrate for database migrations
brew install golang-migrate

# Optional: Install make if not present
brew install make
```

After installing OrbStack, launch it once to complete initialization. It will start automatically in the background when needed.

---

## Initial Setup

### 1. Start Infrastructure Services

Navigate to your project directory and start the infrastructure containers:

```bash
cd /path/to/propvest-backend

# Start Postgres, Redis, and RabbitMQ
docker compose up -d postgres redis rabbitmq
```

Wait for services to become healthy (~10-15 seconds), then verify:

```bash
docker ps
```

You should see three healthy containers:
- `propvest_postgres` on port 5435
- `propvest_redis` on port 6379
- `propvest_rabbitmq` on ports 5672 and 15672

### 2. Set Up Environment Variables

Copy the local development configuration:

```bash
cp .env.local .env
```

The `.env.local` file contains `localhost` addresses for connecting to the containerized services from your Mac.

**Important**: Never commit `.env` to git - it's already in `.gitignore`

### 3. Run Database Migrations

Create all the database tables and schema:

```bash
make migrate-up
```

This applies all pending migrations to your Postgres database.

### 4. Run the API Locally

Start the API server:

```bash
make run
```

This command:
1. Copies `.env.local` to `.env` (ensuring localhost addresses)
2. Starts the API server with `go run ./cmd/api`

The API will be available at http://localhost:8081

### 5. Verify Everything is Working

Test the health endpoint:

```bash
curl http://localhost:8081/health
```

You should see a successful response indicating the API is running.

---

## Key Differences from Windows/Podman

Your project is configured for Windows with Podman. On Mac with OrbStack:

1. **Use `docker compose`** instead of `podman compose` - OrbStack provides a full Docker-compatible CLI
2. **The Makefile's `up`/`down` targets work directly** - no need for the special `compose-*` targets (which are Windows-specific)
3. **No machine to start** - OrbStack auto-starts its VM when needed (unlike Podman which requires `podman machine start`)
4. **Named pipes vs Unix sockets** - OrbStack uses standard Unix sockets, so no special `DOCKER_HOST` configuration needed

---

## Daily Development Workflow

### Starting Your Development Environment

```bash
# 1. Start infrastructure (if not already running)
docker compose up -d postgres redis rabbitmq

# 2. Run the API
make run
```

### Stopping Services

```bash
# Stop the API: Press Ctrl+C in the terminal where it's running

# Stop infrastructure containers
docker compose stop postgres redis rabbitmq

# Or completely remove containers and volumes
docker compose down -v
```

---

## Running the Worker

If you need to run the background worker locally:

```bash
go run ./cmd/worker
```

Run this in a separate terminal window alongside the API.

---

## Useful Commands

### Infrastructure Management

```bash
# View container logs
docker logs propvest_postgres
docker logs propvest_redis
docker logs propvest_rabbitmq

# Access database directly
docker exec -it propvest_postgres psql -U propvest -d propvest

# Restart a specific service
docker compose restart postgres
```

### Database Management

```bash
# Check current migration version
make migrate-version

# Run migrations (apply pending changes)
make migrate-up

# Rollback last migration
make migrate-down

# Create a new migration
make migrate-create name=add_new_feature
```

### Reset Database (Development Only)

```bash
# Terminate connections and drop database
docker exec propvest_postgres psql -U propvest -d postgres -c "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname='propvest' AND pid != pg_backend_pid();"
docker exec propvest_postgres psql -U propvest -d postgres -c "DROP DATABASE propvest;"
docker exec propvest_postgres psql -U propvest -d postgres -c "CREATE DATABASE propvest;"

# Recreate schema
make migrate-up
```

---

## Running Everything in Docker (Alternative)

If you prefer to run the API and worker in containers too:

```bash
# Start all services including API and worker
docker compose up -d
```

**Note**: You'll need to rebuild the Docker image after code changes:

```bash
docker compose up -d --build
```

---

## Troubleshooting

### Can't Connect to Docker Daemon

**Problem**: Error messages about connecting to Docker daemon

**Solution**: 
1. Make sure OrbStack is running (launch the OrbStack app)
2. Or run `orbstack` in terminal to start it
3. OrbStack runs in the background and should auto-start when needed

### Port Already in Use

**Problem**: One of the ports (5435, 6379, 5672, or 8081) is already in use

**Solution**:
```bash
# Find what's using the port (example for 8081)
lsof -i :8081

# Kill the process
kill -9 <PID>

# Or change the port in docker-compose.yml
```

### Error: "lookup postgres: no such host"

**Problem**: The API is trying to use Docker hostnames instead of localhost

**Solution**:
```bash
# Ensure .env.local exists and has localhost addresses
cat .env.local

# Then run:
make run
```

### Error: "Dirty database version"

**Problem**: Migrations were interrupted or failed partway through

**Solution**:
```bash
# Force the migration to the last known good version (e.g., 16)
make migrate-force version=16

# Then run migrations again
make migrate-up
```

### Database Connection Refused

**Problem**: Can't connect to Postgres on port 5435

**Solution**:
```bash
# Check if container is running and healthy
docker ps

# View logs for errors
docker logs propvest_postgres

# Restart the container
docker compose restart postgres

# Wait for health check to pass
docker ps
```

### RabbitMQ Not Ready

**Problem**: Application can't connect to RabbitMQ

**Solution**:
```bash
# Check RabbitMQ status
docker logs propvest_rabbitmq

# Access management UI
open http://localhost:15672
# Login: propvest / password

# Restart if needed
docker compose restart rabbitmq
```

---

## Frontend Integration

If you're also running the PropVest frontend:

1. Make sure infrastructure containers are running
2. API is running locally (`make run`)
3. Frontend dev server is running (`npm run dev` in propvest-app directory)

The frontend (Vite on port 3000) proxies `/api/*` requests to `http://localhost:8081`, so the backend must be accessible at that address.

---

## Environment Files Reference

- **`.env`**: Used by the application at runtime (auto-generated by `make run`)
- **`.env.local`**: Local development config with `localhost` addresses
- **`.env.example`**: Template for new developers
- **`.env.test`**: Test environment configuration

---

## Service Ports

| Service    | External Port | Internal Port | Purpose                    |
|------------|---------------|---------------|----------------------------|
| Postgres   | 5435          | 5432          | Database                   |
| Redis      | 6379          | 6379          | Caching & sessions         |
| RabbitMQ   | 5672          | 5672          | Message queue (AMQP)       |
| RabbitMQ UI| 15672         | 15672         | Management interface       |
| API        | 8081          | 8081          | REST API                   |

---

## Additional Resources

- **DEV-COMMANDS.md**: Additional development commands and scripts
- **QUICK-START.md**: Quick reference guide
- **LOCAL_DEV_SETUP.md**: Windows-specific local development guide
- **docker-compose.yml**: Service definitions and configuration

---

## Getting Help

If you encounter issues not covered in this guide:

1. Check the logs: `docker logs <container_name>`
2. Verify service health: `docker ps`
3. Check OrbStack status in the OrbStack app
4. Review environment variables in `.env.local`
5. Ensure all prerequisites are installed and up to date

