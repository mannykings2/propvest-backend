# Importing Database Dump to DataGrip on Mac

This guide explains how to import your PropVest database dump file from Windows into DataGrip on your Mac.

---

## Method 1: Using DataGrip's Built-in Restore (Easiest)

### Step 1: Copy the Dump File to Your Mac

From your Windows machine:
1. Use a USB drive, cloud storage (Dropbox, Google Drive), or AirDrop
2. Or email it to yourself
3. Save it somewhere accessible, like `~/Downloads/propvest_backup.dump`

### Step 2: Create the Target Database in DataGrip

1. **Open DataGrip** on your Mac
2. **Connect to your PostgreSQL server** (OrbStack or local)
3. **Right-click** on your PostgreSQL connection → **New** → **Database**
4. **Name it:** `propvest` (or whatever you want)
5. **Click OK**

### Step 3: Restore Using DataGrip

1. **Right-click** on the `propvest` database
2. Select **SQL Scripts** → **Run SQL Script**
3. Browse to your dump file
4. Click **Run**

---

## Method 2: Using Terminal + OrbStack (Recommended for .dump files)

Since OrbStack is running PostgreSQL in a container, use this approach:

### Step 1: Ensure OrbStack PostgreSQL is Running

```bash
# Check if Postgres container is running
docker ps | grep postgres

# If not running, start your infrastructure
docker compose up -d postgres redis rabbitmq
```

### Step 2: Copy Dump File into Container

```bash
# Copy from Mac to container
docker cp ~/Downloads/propvest_backup.dump propvest_postgres:/tmp/restore.dump
```

### Step 3: Restore the Database

```bash
# Option A: Restore to a new database
docker exec -it propvest_postgres createdb -U propvest propvest_imported
docker exec -it propvest_postgres pg_restore -U propvest -d propvest_imported /tmp/restore.dump

# Option B: Restore to existing database (WARNING: will overwrite!)
docker exec -it propvest_postgres pg_restore -U propvest -d propvest -c /tmp/restore.dump
```

**Note:** The `-c` flag drops existing objects before restoring.

### Step 4: Connect DataGrip to the Imported Database

1. Open **DataGrip**
2. Click **+** → **Data Source** → **PostgreSQL**
3. Enter connection details:
   - **Host:** `localhost`
   - **Port:** `5435` (or your mapped port)
   - **Database:** `propvest_imported`
   - **User:** `propvest`
   - **Password:** `password`
4. Click **Test Connection**
5. Click **OK**

---

## Method 3: Convert Dump to SQL (If pg_restore Fails)

If the binary dump doesn't work, convert it to plain SQL:

### On Windows (Before Transferring)

```powershell
# Convert to plain SQL
podman exec propvest_postgres pg_restore /tmp/propvest_backup.dump --data-only --no-owner --no-acl > propvest_data.sql
```

Then transfer `propvest_data.sql` to your Mac.

### On Mac

```bash
# Import SQL file
docker exec -i propvest_postgres psql -U propvest -d propvest < ~/Downloads/propvest_data.sql
```

Or use DataGrip's **Run SQL Script** feature to execute the SQL file.

---

## Method 4: Direct Connection (If Both Machines on Same Network)

If your Windows and Mac are on the same local network:

### On Windows

1. Find your Windows IP address:
```powershell
ipconfig
# Look for IPv4 Address (e.g., 192.168.1.100)
```

2. Expose Postgres port:
```powershell
# Edit docker-compose.yml to bind to 0.0.0.0
ports:
  - "0.0.0.0:5435:5432"

# Restart containers
podman compose down
podman compose up -d
```

3. Allow through Windows Firewall:
   - Open **Windows Defender Firewall**
   - **Inbound Rules** → **New Rule**
   - **Port** → TCP → **5435**
   - **Allow**

### On Mac

Connect directly in DataGrip:
- **Host:** `192.168.1.100` (your Windows IP)
- **Port:** `5435`
- **Database:** `propvest`
- **User:** `propvest`
- **Password:** `password`

No import needed - you're connecting to the live database!

---

## Verify the Import

After importing, verify the duplicate payments are there:

```sql
-- Count duplicate payments
SELECT COUNT(*) as duplicate_count
FROM wallet_transactions 
WHERE reference LIKE '%-DUP';

-- Should return: 23

-- View sample duplicates
SELECT reference, amount, created_at 
FROM wallet_transactions 
WHERE reference LIKE 'DEP-%' 
ORDER BY created_at 
LIMIT 10;
```

---

## Quick Reference: Common pg_restore Options

| Option | Purpose |
|--------|---------|
| `-c` | Clean (drop) database objects before creating |
| `-C` | Create the database before restoring |
| `--data-only` | Restore only data, not schema |
| `--schema-only` | Restore only schema, not data |
| `-d database` | Target database name |
| `-U username` | PostgreSQL username |
| `-v` | Verbose output |
| `--no-owner` | Skip ownership restoration |
| `--no-acl` | Skip access privileges |

---

## Troubleshooting

### "pg_restore: error: could not execute query"

**Problem:** Schema conflicts or missing tables

**Solution:**
```bash
# Restore with --clean to drop existing objects first
docker exec -it propvest_postgres pg_restore -U propvest -d propvest -c --if-exists /tmp/restore.dump
```

### "database does not exist"

**Problem:** Target database not created

**Solution:**
```bash
# Create database first
docker exec -it propvest_postgres createdb -U propvest propvest_imported

# Then restore
docker exec -it propvest_postgres pg_restore -U propvest -d propvest_imported /tmp/restore.dump
```

### DataGrip "Can't download driver"

**Problem:** DataGrip needs PostgreSQL JDBC driver

**Solution:**
1. In DataGrip connection dialog, click **Download** at the bottom
2. Wait for driver installation
3. Click **Test Connection** again

### "Port 5435 already in use" on Mac

**Problem:** Another service using the port

**Solution:**
```bash
# Check what's using the port
lsof -i :5435

# Either stop that service, or use a different port in docker-compose.yml
```

---

## Recommended Approach for Your Use Case

Since you're testing the duplicate payment fix on Mac with OrbStack:

1. **Copy the dump file** to your Mac (USB/cloud/email)
2. **Use Method 2** (Terminal + pg_restore) - most reliable for binary dumps
3. **Connect DataGrip** to the restored database
4. **Verify** the 23 duplicate payments are present

**Commands:**
```bash
# 1. Copy dump to container
docker cp ~/Downloads/propvest_backup.dump propvest_postgres:/tmp/restore.dump

# 2. Create database
docker exec propvest_postgres createdb -U propvest propvest_imported

# 3. Restore
docker exec propvest_postgres pg_restore -U propvest -d propvest_imported /tmp/restore.dump

# 4. Verify
docker exec propvest_postgres psql -U propvest -d propvest_imported -c "SELECT COUNT(*) FROM wallet_transactions WHERE reference LIKE '%-DUP';"
```

Then connect DataGrip to `localhost:5435`, database `propvest_imported`.

---

## Connection Settings for DataGrip (Mac with OrbStack)

```
Host: localhost
Port: 5435
Database: propvest_imported
User: propvest
Password: password
SSL: disabled (sslmode=disable)
```

These should match your `.env.local` configuration from the OrbStack setup guide.

---

## Notes

- The dump file contains the schema, data, indexes, and constraints
- The 23 duplicate payment pairs are included in the data
- You can safely import multiple times by creating different database names
- OrbStack on Mac uses standard Docker commands (not `podman`)
- The database will be accessible at `localhost:5435` just like on Windows

---

## Quick Test After Import

```sql
-- Should return 23
SELECT COUNT(*) FROM wallet_transactions WHERE reference LIKE '%-DUP';

-- View timing between duplicates
SELECT 
    REPLACE(wt1.reference, '-DUP', '') as base_reference,
    wt1.amount / 10000.0 as amount_naira,
    wt1.created_at as first_tx,
    wt2.created_at as second_tx,
    EXTRACT(EPOCH FROM (wt2.created_at - wt1.created_at)) * 1000 as gap_milliseconds
FROM wallet_transactions wt1
JOIN wallet_transactions wt2 ON wt2.reference = wt1.reference || '-DUP'
WHERE wt1.reference LIKE 'DEP-%' AND wt1.reference NOT LIKE '%-DUP'
ORDER BY wt1.created_at
LIMIT 5;
```

This should show 5 duplicate pairs with timing gaps of 200-500 milliseconds.
