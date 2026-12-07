# Crypto deposits — Sepolia test mode

Status: **C1 and C2 implemented (schema, models, config, RPC client + transfer
log decoding + address derivation). C3–C6 are NOT implemented yet — they credit
a wallet, which is exactly the flow DIRECT_PAYMENTS_PLAN.md exists to remove.
Read §10 before touching C3/C4.** The design below credits a *wallet*, which
is exactly the flow [`DIRECT_PAYMENTS_PLAN.md`](DIRECT_PAYMENTS_PLAN.md) exists
to remove: a user-owed, redeemable balance. §10 records the review and the
modification needed to revive it.

Scope was deliberately test-only: Sepolia test funds have no monetary value, so
this wires a real end-to-end deposit flow (address → on-chain transfer →
confirmed → credited → ledger posted) without touching production money or
production crypto compliance.

## 1. What Sepolia gives us

| Thing | Value |
|---|---|
| Network | Ethereum Sepolia, chain ID `11155111` |
| Gas token | test ETH (faucets: Alchemy, Chainlink, Google Cloud, QuickNode) |
| Stablecoin | Circle test USDC, `0x1c7D4B196Cb0C7B01d743Fbc6116a902379C7238`, **6 decimals** |
| Faucet | `https://faucet.circle.com` — 20 USDC / 2 h / address |
| Explorer | `https://sepolia.etherscan.io` |

Test ETH is only needed by the *sender* to pay gas. The platform only needs a
public address, an RPC endpoint, and the token contract.

## 2. Options considered

| Option | Verdict |
|---|---|
| Hosted crypto checkout (Coinbase Commerce, NOWPayments, CoinGate) | **Rejected.** They settle on mainnet; none offer Sepolia, so there is no test mode. It would also add a second PSP and a second reconciliation surface for zero benefit here. |
| Direct on-chain, RPC polling | **Recommended.** Mirrors the Paystack shape we already have: pending record → observe → verify → credit. No new vendor, no webhook to trust. |
| Indexer webhook (Alchemy Address Activity, QuickNode Streams) | **Good accelerator, not the source of truth.** Sub-second notification, but the poller stays as the safety net — the same "webhook + sweep" pattern as deposits today. |

Recommended stack: on-chain watcher + **QuickNode (or Alchemy) Sepolia RPC**;
public RPC (`https://ethereum-sepolia-rpc.publicnode.com`) is fine for a first
smoke test but rate-limits under polling.

## 3. Architecture

```
user ── MetaMask ──► Sepolia USDC transfer ──► platform deposit address (per user)
                                                   │
                        webhook (optional) ────────┤
                        poller (every 30s) ────────┤
                                                   ▼
                                   crypto_deposits (pending, unique tx_hash+log_index)
                                                   │  3 confirmations
                                                   ▼
                        payments row (provider=crypto-sepolia, reference=CRY-…)
                                                   │
                                                   ▼
                        ledger: DR 1010 clearing / CR 2010 user wallets
                                                   │
                                                   ▼
                                   wallet_transactions(type=deposit, status=completed)
```

Key properties, all inherited from the existing money layer:

- **One address per user per chain**, created at first request and reused. Receiving
  needs only the public address — **no hot private key is stored**. Test keys are
  worthless and mainnet would use a custody provider / multisig, so key management
  is explicitly out of scope here.
- **Idempotent by chain position**: unique index on `(tx_hash, log_index)`. A
  replayed webhook, a rescan or a reorg re-delivery inserts nothing new and never
  credits twice.
- **Verification, not trust**: an incoming event only creates a *candidate*. The
  credit happens after the backend reads the receipt itself and counts
  confirmations, exactly as `VerifyTransaction` guards Paystack webhooks.
- **Token whitelist**: only the configured USDC contract is accepted; any other
  ERC-20 sent to the address is recorded as `ignored` with a reason, never credited.
- **Test peg**: `CRYPTO_KOBO_PER_USDC` (default `100` = ₦1 per USDC) converts test
  USDC to wallet kobo. Every row and wallet transaction carries `test_mode: true`
  and the UI shows "Test funds — no real value". This keeps test volume out of any
  real revenue/reporting read.

## 4. Data model

Migration `000040_crypto_deposits` (implemented — see `internal/database/migrations/000040_crypto_deposits.*.sql`):

```sql
CREATE TABLE crypto_deposit_addresses (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id     UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    network     VARCHAR(20) NOT NULL,          -- 'sepolia'
    address     VARCHAR(42) NOT NULL,          -- 0x… checksummed
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (user_id, network),
    UNIQUE (network, address)
);

CREATE TABLE crypto_deposits (
    id             UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id        UUID NOT NULL REFERENCES users(id),
    network        VARCHAR(20) NOT NULL,
    address        VARCHAR(42) NOT NULL,
    asset          VARCHAR(10) NOT NULL,       -- 'USDC' | 'ETH'
    token_contract VARCHAR(42),
    tx_hash        VARCHAR(66) NOT NULL,
    log_index      INT NOT NULL DEFAULT 0,
    block_number   BIGINT NOT NULL,
    amount_units   NUMERIC(78,0) NOT NULL,     -- token base units
    usdc_amount    NUMERIC(38,6) NOT NULL,
    kobo_credited  BIGINT NOT NULL DEFAULT 0,
    confirmations  INT NOT NULL DEFAULT 0,
    status         VARCHAR(20) NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending','confirmed','credited','ignored','orphaned')),
    reason         TEXT,
    payment_id     UUID,
    test_mode      BOOLEAN NOT NULL DEFAULT TRUE,
    raw            JSONB,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (network, tx_hash, log_index)
);

CREATE TABLE crypto_scan_cursor (
    network      VARCHAR(20) PRIMARY KEY,
    last_block   BIGINT NOT NULL DEFAULT 0,
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
```

`users` is untouched; the address table is per-network so Base Sepolia can be
added later without a migration of existing rows.

## 5. Components

1. **`internal/payments/crypto/sepolia.go`** — thin JSON-RPC client:
   `BlockNumber`, `GetLogs(fromBlock,toBlock,address,topic0,topic1)`,
   `TransactionReceipt(hash)`, `ERC20Decimals/Symbol` (cached), plus
   `TransferTopic = 0xddf252ad…523b3ef` decoding (`topics[1]` from,
   `topics[2]` to, `data` amount). `github.com/ethereum/go-ethereum` only for
   `common.Address` checksum + key→address generation; everything else is
   `net/http` + `encoding/json`.
2. **`internal/services/crypto_service.go`** — `EnsureAddress`, `ScanOnce`
   (cursor → head, insert candidates), `ConfirmPending` (receipt + confirmation
   count), `Credit` (payments row → ledger journal → wallet transaction).
3. **`internal/handlers/crypto.go`** + routes:
   - `GET  /api/v1/wallet/crypto/address` → address, network, chain id, asset,
     contract, min amount, `kobo_per_usdc`
   - `GET  /api/v1/wallet/crypto/deposits` → the user's deposits with status
   - `POST /api/v1/webhooks/crypto` → Alchemy/QuickNode notification (optional;
     re-verifies by RPC, never credits on the payload)
   - `GET  /api/v1/admin/finance/crypto/deposits` → queue view (pending, ignored,
     credited), `POST …/rescan`
4. **`cmd/worker/crypto_watcher.go`** — 30 s ticker: `ConfirmPending` then
   `ScanOnce`; wired next to the existing deposit reconciliation sweep.
5. **Frontend** — third tab in `AddFundsWidget`: "Crypto (test)", showing the
   address + QR, the Sepolia network warning, the USDC amount implied by the
   entered naira, and a poll of `GET /wallet/crypto/deposits` until `credited`.
   Detailed in `docs/CRYPTO_UI_IMPLEMENTATION_PLAN.md`.

## 6. Configuration

```dotenv
CRYPTO_ENABLED=false
CRYPTO_NETWORK=sepolia
CRYPTO_CHAIN_ID=11155111
CRYPTO_RPC_URL=https://your-sepolia-endpoint.quiknode.pro/…
CRYPTO_ASSET=USDC
CRYPTO_TOKEN_CONTRACT=0x1c7D4B196Cb0C7B01d743Fbc6116a902379C7238
CRYPTO_CONFIRMATIONS=3
CRYPTO_KOBO_PER_USDC=100          # test peg: 1 test USDC = ₦1
CRYPTO_SCAN_INTERVAL_SECONDS=30
CRYPTO_MAX_DEPOSIT_USDC=1000      # faucet-scale cap
CRYPTO_WEBHOOK_SECRET=            # only if the indexer webhook is enabled
```

Config validation: `CRYPTO_ENABLED=true` with any network other than `sepolia`
refuses to start unless `APP_ENV != production` **and**
`CRYPTO_NETWORK` is explicitly `sepolia`. Nothing here can move real money.

## 7. Implementation phases

| # | Work | Size | Done when |
|---|---|---|---|
| C1 | Migration + models + config keys + testnet guard | S | `go build ./...` clean; migration up/down round-trips |
| C2 | Sepolia RPC client + USDC Transfer decoding + unit tests against recorded log fixtures | M | decimals/amount parsing exact for 6-dp USDC; ETH path covered |
| C3 | `EnsureAddress`, `ScanOnce`, `ConfirmPending`, `Credit` (payments + `ledger.Deposit`) | M | a fixture deposit credits exactly once; duplicate scan is a no-op |
| C4 | Routes + handler DTOs + frontend Crypto tab (address, QR, status polling) | M | user sees pending → credited in the UI |
| C5 | Worker watcher + admin queue + reconciliation line (credited crypto deposits == 1010 legs) | S | nightly check includes crypto and passes |
| C6 | Docs + `.env.example` + live Sepolia run | S | 1 test USDC sent from MetaMask credits the wallet; rescan finds a deliberately missed deposit |

## 8. Test checklist (local, before calling it done)

1. `CRYPTO_ENABLED=true`, API + worker running, user signed in.
2. `GET /wallet/crypto/address` returns a stable address for the same user, a
   different one for a second user.
3. Send 1 test USDC from MetaMask → deposit row `pending` → `confirmed` →
   `credited`; wallet `main_balance` rises by the pegged amount; ledger journal
   balances (DR 1010 / CR 2010).
4. Re-deliver the webhook / re-run `ScanOnce` → no second row, no second credit.
5. Send to a *different* user's address → credited to that user only.
6. Send a non-whitelisted ERC-20 → `ignored`, wallet untouched.
7. Stop the worker, send USDC, restart → rescan picks it up (webhook-less path).
8. Admin queue lists the deposit; `GET /admin/finance/fees` and revenue totals
   are unchanged by `test_mode` credits.

## 9. Risks / boundaries

- **Regulatory:** accepting crypto for an investment product in Nigeria is a
  licensing question (CBN/ISA VASP rules), not an engineering one. Test mode is
  safe precisely because nothing of value changes hands; a production on-ramp
  needs counsel sign-off first.
- **Peg drift:** a fixed test peg means crypto credits are not price-accurate.
  That is intentional — do not represent test credits as real balances in any
  external communication.
- **Reorgs:** Sepolia reorgs are short but real; the 3-confirmation gate plus
  `orphaned` status on a vanished receipt covers it.
- **Faucet limits** (20 USDC / 2 h) cap demo throughput; that is fine for QA.
- **Never persist a private key** for these addresses. Receiving does not need
  one, and test funds are not worth sweeping.

## 10. Review (Nov 2026): the plan needs one structural change

### What is actually being proposed here, in plain terms

You give each user their own Ethereum Sepolia address. They send test USDC from
MetaMask. A background job reads the chain, sees the transfer, waits for three
confirmations, and then **adds naira to that user's wallet** at a fixed fake rate
(1 test USDC = ₦1). Everything else — the unique `(tx_hash, log_index)` index, the
confirmation gate, the token whitelist — exists to make sure a deposit is
credited **exactly once** and only for the right token.

That is a sound, small design *for the stated goal* (a testnet demo of an
on-chain watcher). Three parts are worth knowing as a junior engineer:

| Piece | Why it exists |
|---|---|
| `crypto_deposits` row per `(tx_hash, log_index)` | An ERC-20 transfer is identified on-chain by its transaction and its log position. That pair is the idempotency key; a replayed webhook or a rescan inserts nothing. |
| 3 confirmations before crediting | A chain can reorganise. Until enough blocks sit on top, the "transfer" might vanish. Below the threshold the row is `pending`; if the receipt disappears it becomes `orphaned`. |
| Whitelist one token contract | Otherwise anyone can deploy a token called "USDC" and mint themselves a balance. Only `topics[0] = Transfer`, `topics[2] = our address`, `contract = configured USDC` counts. |

Also note what it deliberately avoids: **no private keys**. Receiving needs only
the public address, so the platform never holds a key that could be stolen.

### Why it cannot ship as written

The doc's own §9 says the regulatory question is "not an engineering one". That is
true, and it is now the blocking issue, not a footnote:

1. **It credits a wallet.** `DIRECT_PAYMENTS_PLAN.md` removes top-ups precisely
   because a user-owed redeemable balance is e-money, and only an MMO licence
   permits holding customer funds in Nigeria (CBN PSP categorisation, 2020).
   A crypto on-ramp that credits a balance is the same licensed activity with an
   extra licence problem stacked on top.
2. **Crypto is a second, harder perimeter.** Accepting crypto for an investment
   product in Nigeria raises VASP/digital-asset questions under the ISA 2025 on
   top of the CIS/REIS question the product already carries. Test funds dodge
   this only while they are worthless *and* unmarketable.
3. **The peg makes it un-reusable.** `CRYPTO_KOBO_PER_USDC=100` is a demo
   convenience. Any production version needs a real price feed, which is a new
   dependency with its own failure mode.

### The modification (choose one, don't do both)

**Option A — park it (recommended).** Keep this file as reference; delete it from
the roadmap. The on-chain watcher is a genuinely nice pattern, but it solves a
problem we are no longer allowed to have: funding a platform balance.

**Option B — re-scope it as a direct payment method.** Then the credit target
changes and three sections above are wrong as written:

| Section | Change |
|---|---|
| §3 diagram | Terminal step is no longer `wallet_transactions(type=deposit)`. The deposit row links to a `payment_intents` row (see `DIRECT_PAYMENTS_PLAN.md` §5) and the journal is **DR 1010 clearing / CR 2200 investment holdings** — money buys a position, never a balance. |
| §4 schema | `crypto_deposits.payment_id` becomes `payment_intent_id UUID REFERENCES payment_intents(id)`; `kobo_credited` disappears (the intent already carries the amount). `crypto_deposit_addresses` stays as-is. |
| §6 config | Drop `CRYPTO_KOBO_PER_USDC`; an intent is priced in naira and the required USDC is quoted at credit time. Add a quote TTL — a rate without an expiry is an arbitrage. |
| §5 components | `Credit` is replaced by `checkoutService.FulfillIntent`; the watcher's only job becomes "confirm this transfer, then hand the intent to the same fulfilment path a card payment uses". |
| §7 phases | C3 and C4 collapse into the checkout work; what remains is C1 (schema), C2 (RPC client + decoding, which is the actual testable value here) and C5/C6. |

Either way, **do not implement C3/C4 before `DIRECT_PAYMENTS_PLAN.md` P1–P3**,
or the code will be building a wallet-credit path we then have to delete.

### If the goal is just "show a working testnet watcher"

Then scope it to C1 + C2 alone, as a standalone package with fixture-based tests
and no routes, no worker wiring, no wallet code. That is a self-contained, useful
piece of engineering (JSON-RPC client, `Transfer` log decoding, confirmation
counting) that can sit dormant until a decision is made — and it cannot possibly
move money in the meantime.
