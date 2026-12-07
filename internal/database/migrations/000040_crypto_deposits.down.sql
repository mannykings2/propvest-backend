-- Reverses 000040_crypto_deposits. All three tables are new in this migration,
-- so dropping them loses no history that predates it.
DROP TRIGGER IF EXISTS trg_crypto_deposits_updated_at ON crypto_deposits;
DROP TABLE IF EXISTS crypto_scan_cursor;
DROP TABLE IF EXISTS crypto_deposits;
DROP TABLE IF EXISTS crypto_deposit_addresses;
