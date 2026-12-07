-- ═══════════════════════════════════════════════════════════════════════════
-- Migration 000040: crypto deposits (Sepolia test mode)
--
-- C1 of docs/CRYPTO_PAYMENTS_SEPOLIA_PLAN.md. Three tables:
--
--   crypto_deposit_addresses  one receive-only address per user per network
--   crypto_deposits           one row per on-chain Transfer, idempotent by
--                             (network, tx_hash, log_index)
--   crypto_scan_cursor        how far the watcher has read each chain
--
-- Why (network, tx_hash, log_index) is the unique key: an ERC-20 transfer is
-- identified on-chain by its transaction hash plus its position in that
-- transaction's log list. Replaying a webhook, rescanning a block range or
-- re-delivering a reorg'd log can therefore never insert a second row — and
-- never credit a wallet twice.
--
-- Statuses:
--   pending    seen on chain, not enough confirmations yet
--   confirmed  confirmation threshold reached, credit in progress
--   credited   wallet_transactions row + balanced journal posted
--   ignored    recognised as a transfer but deliberately not credited
--              (wrong token contract, dust, over the test-mode cap)
--   orphaned   the receipt/log vanished (reorg) — never credited
-- ═══════════════════════════════════════════════════════════════════════════

CREATE TABLE IF NOT EXISTS crypto_deposit_addresses (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    network     VARCHAR(20) NOT NULL,          -- 'sepolia'
    address     VARCHAR(42) NOT NULL,          -- 0x… checksummed
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_crypto_address_user UNIQUE (user_id, network),
    CONSTRAINT uq_crypto_address_addr UNIQUE (network, address)
);

CREATE INDEX IF NOT EXISTS idx_crypto_addresses_network
    ON crypto_deposit_addresses (network);

CREATE TABLE IF NOT EXISTS crypto_deposits (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id        UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    network        VARCHAR(20) NOT NULL,
    address        VARCHAR(42) NOT NULL,
    asset          VARCHAR(10) NOT NULL,       -- 'USDC'
    token_contract VARCHAR(42),
    tx_hash        VARCHAR(66) NOT NULL,
    log_index      INT NOT NULL DEFAULT 0,
    block_number   BIGINT NOT NULL,
    amount_units   NUMERIC(78,0) NOT NULL,     -- token base units (6-dp USDC)
    usdc_amount    NUMERIC(38,6) NOT NULL,     -- human amount, same units
    kobo_credited  BIGINT NOT NULL DEFAULT 0,
    confirmations  INT NOT NULL DEFAULT 0,
    status         VARCHAR(20) NOT NULL DEFAULT 'pending',
    reason         TEXT,
    payment_id     UUID REFERENCES payments(id),
    test_mode      BOOLEAN NOT NULL DEFAULT TRUE,
    raw            JSONB,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_crypto_deposit_status
        CHECK (status IN ('pending','confirmed','credited','ignored','orphaned')),
    CONSTRAINT uq_crypto_chain_pos UNIQUE (network, tx_hash, log_index)
);

CREATE INDEX IF NOT EXISTS idx_crypto_deposits_user
    ON crypto_deposits (user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_crypto_deposits_status
    ON crypto_deposits (status, created_at);
CREATE INDEX IF NOT EXISTS idx_crypto_deposits_payment
    ON crypto_deposits (payment_id);

DROP TRIGGER IF EXISTS trg_crypto_deposits_updated_at ON crypto_deposits;
CREATE TRIGGER trg_crypto_deposits_updated_at
    BEFORE UPDATE ON crypto_deposits
    FOR EACH ROW
    EXECUTE FUNCTION update_updated_at_column();

CREATE TABLE IF NOT EXISTS crypto_scan_cursor (
    network      VARCHAR(20) PRIMARY KEY,
    last_block   BIGINT NOT NULL DEFAULT 0,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

COMMENT ON TABLE crypto_deposit_addresses IS
    'Receive-only per-user crypto addresses (test mode). No private key is ever stored for these.';
COMMENT ON TABLE crypto_deposits IS
    'On-chain deposits. Idempotent by (network, tx_hash, log_index); credited exactly once into payments + wallet_transactions + the ledger.';
COMMENT ON COLUMN crypto_deposits.kobo_credited IS
    'Naira credited at the configured test peg (CRYPTO_KOBO_PER_USDC). Zero until the row is credited.';
