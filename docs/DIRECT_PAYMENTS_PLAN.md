# Direct payments — retire the stored-value wallet

**Status:** plan, not implemented. Decision owner: Founders + Compliance.
**Supersedes:** the "top up your wallet, then invest from it" model in
`docs/ADMIN_AND_DEVELOPER_PORTALS_PLAN.md` and the wallet-credit step in
`docs/CRYPTO_PAYMENTS_SEPOLIA_PLAN.md`.

---

## 0. TL;DR

Today a user *loads money into a PropVest wallet* and invests from that balance.
That makes PropVest the party that **owes the customer a redeemable balance** —
which is the definition of e-money, and in Nigeria only a **Mobile Money
Operator (MMO)** licence permits holding customer funds. We do not have one.

After this change:

| Money | Where it lives | How it moves |
|---|---|---|
| Investment purchase | Never in a wallet | Paystack charge straight to the property position |
| Bonus / refund / goodwill | `wallets` credits balance | Withdrawal to the user's bank only |
| Rental & exit proceeds | `wallets` earnings balance | Withdrawal to bank (Phase 5: automatic payout) |

No top-ups. No "pay for an investment from your wallet balance". The wallet
becomes a **small payable we owe for reasons that are not a payment**
(we granted a bonus, we owe a refund, we credited a return), never a
prepaid account the user funds.

---

## 1. Why — the regulatory line

The CBN's PSP categorisation is explicit: **"Only MMOs are permitted to hold
customer funds. Companies with licences within any of the other categories are
not permitted to hold customer funds."**
([CBN, Categorization of PSPs](https://www.cbn.gov.ng/Out/2020/CCD/Categorization%20of%20PSPs.pdf))
MMO minimum capital is ₦2bn plus ₦2bn escrow — not a launch-stage option.

Paystack's licence (Switching & Processing) lets **Paystack** process and settle
our collections; it does not let **us** keep a customer balance. `LICENCE_POSTURE.md`
§1 already flags this as open decision **L1** ("Does the wallet need an MMO
licence?"), and the answer the code currently implies is "yes, if it keeps
accepting top-ups". This plan removes the question instead of answering it.

Two useful consequences:

- **Refunds and bonuses stay legal.** A bonus, a refund, or a goodwill credit is
  a debt we owe for a specific reason, paid out through Paystack. That is a
  payable, not an issuable stored value.
- **Settlement stays where it already is.** Money enters at 1010 settlement
  clearing and leaves by Paystack transfer; the app models the batches
  (Phase 7 settlement import) and nothing else changes.

What this plan does **not** fix: the pooled real-estate product is still a
probable CIS/REIS requiring SEC registration (decision **L2**). That gate is
independent and remains open.

---

## 2. What the wallet becomes

The three balances stay as columns (`main_balance`, `locked_balance`,
`earnings_balance`) so the schema, reconciliation SQL and dashboard keep
working. Their **meaning** changes; the API keeps returning them, and the
frontend labels them "Credits", "Reserved", "Earnings".

| Action | Allowed after this change? |
|---|---|
| `POST /wallet/deposit` (card/bank top-up) | **No** — 410 Gone |
| Paystack charge that credits `main_balance` | **No** — charge now funds an investment |
| Admin grants a bonus / goodwill credit | Yes → `main_balance` + `wallet_credits` row |
| Paystack refund lands | Yes → `main_balance` + `wallet_credits` row (`source=refund`) |
| Rental distribution | Yes → `earnings_balance` (Phase 5: auto-paid to bank) |
| Investment refund reverses | Yes → `earnings_balance` or credits, per the refund policy |
| Withdraw credits to bank | Yes — existing withdrawal flow, unchanged |
| Use credits to buy an investment | **No** (see D2) |

`main_balance` is therefore **withdraw-only**. That single sentence is the whole
regulatory posture: a balance you can only take out is a payable; a balance you
can pay in and spend inside the platform is e-money.

---

## 3. Money flows

### Investment purchase — before

```
user → Paystack charge → payments row → wallets.main_balance += amount
user clicks Invest → main_balance -= amount → investments row
ledger: DR 1010 / CR 2010   then   DR 2010 / CR 2200
```

Two hops, and between them the user owns a redeemable balance.

### Investment purchase — after

```
user picks slots → POST /checkout/investments
  → server prices it (slots × unit_price), writes payment_intents(pending)
  → Paystack initialize, reference = PI-xxxxxxxxxxxx
  → user pays on Paystack
webhook charge.success → verify with Paystack → one DB transaction:
  → re-validate property + slots (still open, still the same price)
  → investments row, properties.units_sold/raised_amount +=
  → ledger: DR 1010 settlement clearing / CR 2200 investment holdings
  → payment_intents.status = paid
```

One hop. At no instant does the user own a PropVest balance they could redeem,
and the ledger never touches 2010 for a purchase.

### Refund

```
refund owed (cancelled investment, sold-out race, dispute lost)
  → credit wallet_credits(source=refund) + ledger DR 2015 refunds payable / CR 2010
  → user withdraws → existing withdrawal flow → DR 2010 / CR 1010
```

---

## 4. Decisions

| # | Decision | Reason |
|---|---|---|
| **D1** | Remove customer-funded top-ups entirely. `/wallet/deposit` and `/wallet/deposit/callback` return 410 with a machine-readable code so the frontend can show "pay at checkout instead". | The top-up is the licensed activity. Feature-flagging it leaves the licence exposure in the codebase. |
| **D2** | Credits are **not spendable** on investments or off-plan; withdraw-only. | Spending credits reintroduces "balance buys product", needs reservation/locking, and blurs the payable/e-money line for a small UX gain. Add redemption later behind counsel sign-off if marketing wants it. |
| **D3** | Add a `payment_intents` table rather than reusing `payments`. | `payments` is a gateway lifecycle log with no property/slots columns; intents are the order being paid for. `payments` stays for withdrawals and for historical deposits. |
| **D4** | Price and slot count are resolved **twice**: at intent creation and again inside the fulfilment transaction. | Slots are not reserved while the user is on Paystack's page. Re-validating inside the transaction is what prevents overselling; no separate reservation table. |
| **D5** | A paid intent that can no longer be fulfilled is **auto-refunded** via `POST /refund` and marked `refunded`. | Money must never be held while we decide. Paystack's refund API is referenced by our own reference, so it is idempotent. |
| **D6** | Existing balances are grandfathered as withdraw-only credits. | No conversion, no clawback, no forced payout at deploy. The migration only stops new credits from arriving by top-up. |
| **D7** | Reconciliation is unchanged in shape; the deposit backfill branch is retired. | `sum(2010) == main − locked`, `sum(2020) == earnings`, `sum(2200) == positions` still hold; only the `deposit` case in `BackfillFromWalletTransactions` stops being used. |

---

## 5. Data model

Migration `000040_direct_payments` (`000038` is taken by off-plan WIP, `000039`
is developer ownership):

```sql
CREATE TABLE IF NOT EXISTS payment_intents (
    id                  UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id             UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    purpose             VARCHAR(30) NOT NULL
        CHECK (purpose IN ('investment','offplan_down_payment')),
    property_id         UUID REFERENCES properties(id) ON DELETE RESTRICT,
    offplan_project_id  UUID,
    slots               INT,
    amount_kobo         BIGINT NOT NULL CHECK (amount_kobo > 0),
    status              VARCHAR(16) NOT NULL DEFAULT 'pending'
        CHECK (status IN ('pending','paid','failed','expired','refunded')),
    provider            VARCHAR(32) NOT NULL DEFAULT 'paystack',
    provider_reference  VARCHAR(255),          -- Paystack reference (== our ref)
    authorization_url   TEXT,
    investment_id       UUID REFERENCES investments(id),
    idempotency_key     VARCHAR(120),
    failure_reason      TEXT,
    expires_at          TIMESTAMPTZ NOT NULL DEFAULT NOW() + INTERVAL '30 minutes',
    paid_at             TIMESTAMPTZ,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_intent_target CHECK (
        (purpose = 'investment'  AND property_id IS NOT NULL AND slots > 0)
     OR (purpose = 'offplan_down_payment' AND offplan_project_id IS NOT NULL)
    )
);

CREATE UNIQUE INDEX IF NOT EXISTS uq_intent_provider_ref
    ON payment_intents (provider, provider_reference)
    WHERE provider_reference IS NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS uq_intent_idem
    ON payment_intents (user_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_intent_user_created
    ON payment_intents (user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_intent_pending_expiry
    ON payment_intents (expires_at) WHERE status = 'pending';

CREATE OR REPLACE TRIGGER update_payment_intents_updated_at
    BEFORE UPDATE ON payment_intents
    FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
```

Migration `000041_wallet_credits`:

```sql
CREATE TABLE IF NOT EXISTS wallet_credits (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id       UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    amount_kobo   BIGINT NOT NULL CHECK (amount_kobo > 0),
    source        VARCHAR(24) NOT NULL
        CHECK (source IN ('bonus','refund','goodwill','dispute_reversal','payout_reversal')),
    reason        TEXT,
    granted_by    UUID REFERENCES users(id),   -- NULL = system
    wallet_txn_id UUID,                        -- wallet_transactions.id of the credit
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_wallet_credits_user ON wallet_credits (user_id, created_at DESC);
```

Ledger accounts to add to `chartOfAccounts` (seeding is idempotent, so this is a
code change in `ledger_service.go`, no data migration):

| Code | Name | Type | Used for |
|---|---|---|---|
| `2015` | Refunds payable | liability | refund owed but not yet paid out |
| `5000` | Bonus & goodwill expense | expense | admin/promo credits (a real cost, booked as one) |

New journals on `LedgerService`:

```go
// CreditGranted: DR 5000 bonus expense / CR 2010 credits   (source=bonus|goodwill)
// RefundPayable: DR 2200 holdings    / CR 2015 refunds payable  (refund decided)
// RefundCredited: DR 2015 refunds payable / CR 2010 credits     (refund parked for payout)
// InvestmentPaid: DR 1010 clearing   / CR 2200 holdings         (direct payment)
```

`InvestmentPaid` is the new one that matters: it is `ledger.Deposit` (which
credits 2010) with 2010 replaced by 2200.

---

## 6. Code changes by file

### New

| File | Contents |
|---|---|
| `internal/models/payment_intent.go` | `PaymentIntent` struct; `IsPending()`, `IsExpired()` |
| `internal/models/wallet_credit.go` | `WalletCredit` struct + source constants |
| `internal/repositories/payment_intent_repository.go` | `Create`, `FindByID`, `FindByReferenceForUpdate`, `MarkPaid`, `MarkFailed`, `ExpireStale`, `ListByUser` — mirrors the existing `PaymentRepository` style |
| `internal/services/checkout_service.go` | `StartInvestmentCheckout`, `StartOffplanCheckout`, `FulfillIntent`, `ExpireStaleIntents`, `GetIntent` |
| `internal/handlers/checkout.go` | the two `POST` handlers + `GET /checkout/:id` |

### Changed

| File | Change |
|---|---|
| `internal/services/investment_service.go` | `CreateInvestment` → `CreateInvestmentFromPayment(ctx, tx, userID, propertyID, slots, reference)` — no wallet lock, no wallet debit, `ledger.InvestmentPaid` instead of `ledger.Investment`. Keep the existing private helper shape so the property/funding/outbox steps are reused verbatim. |
| `internal/services/offplan_service.go` | `Subscribe` splits the same way: `SubscribeFromPayment(...)`, called from fulfilment. The quote/price path stays. |
| `internal/services/wallet_service.go` | Delete `InitiateDeposit` + `CreditFromPaymentReference`. Add `CreditWallet(ctx, userID, amountKobo, source, reason, grantedBy)` — locked wallet, one `wallet_transactions` row (`type: "credit"`), one `ledger_credits` journal, one `wallet_credits` row, notification. `InitiateWithdrawal` is untouched. |
| `internal/payments/paystack` (in `payments.go`) | `InitializeDeposit(email, amount, reference)` → `InitializePayment(ctx, email, amountKobo, reference, metadata, callbackURL)`. `metadata.intent_id` and `metadata.purpose` are set so the webhook can route without parsing the reference format. Add `Refund(ctx, reference, amountKobo, reason)`. |
| `internal/handlers/wallet.go` | `InitiateDeposit`/`HandleDepositCallback` → 410 `deposits_disabled` (keep the handler names and routes so old clients get a clear error, not a 404). `HandleWebhook` routes `charge.success` to `checkoutService.FulfillIntent` and keeps `transfer.*` on the withdrawal path. |
| `internal/routes/v1/routes.go` | Add `authenticated.POST("/checkout/investments")`, `POST /checkout/offplan`, `GET /checkout/:id`. Keep `/wallet/deposit` mounted (410). Remove `/wallet/deposit/callback` from the router description and keep it 410. |
| `internal/dto/` | `CreateInvestmentRequest` → `StartInvestmentCheckoutRequest{PropertyID, Slots, IdempotencyKey}`; response `{intent_id, authorization_url, reference, amount_kobo, expires_at}`. `WalletResponse` gains `credits_expiring_soon` later, not now. |
| `internal/dto/wallet_dto.go` | `DepositResponse` stays for compatibility but is only used by the 410 handler's docs; new `CreditResponse` for admin grants. |
| `cmd/worker/main.go` | Add the intent expiry sweep (every 5 min) next to the deposit reconciliation sweep. |
| Reconcile/backfill | `BackfillFromWalletTransactions` keeps its `deposit` case (historical rows) but no new rows of that type are produced. |

### Admin credits endpoint

`POST /api/v1/admin/users/:id/credits` (`requireRole: admin`), body
`{amount_kobo, source: "bonus"|"goodwill", reason}` → `CreditWallet`. Audit log
row as with every other admin mutation. No "credit up to an arbitrary balance"
endpoint, and definitely no endpoint that lets a credit become a payment.

---

## 7. Fulfilment — the state machine

```
                 POST /checkout/investments
                             │
                   ┌─────────▼─────────┐
                   │  pending (30 min) │◄── expires_at sweep ──► expired
                   └─────────┬─────────┘
        charge.success       │        charge.failed / verify != success
                   ┌─────────▼─────────┐          │
                   │  one TX: re-check │          ▼
                   │  slots + price,   │       failed
                   │  create investment│
                   └─────────┬─────────┘
              ok ┌───────────┴───────────┐ sold out / price moved
                 ▼                       ▼
               paid                  refunded (Paystack /refund, amount = full)
```

Rules the implementation must keep:

1. **Verify, never trust.** `charge.success` is a hint. `FulfillIntent` calls
   `provider.VerifyTransaction(reference)` and checks `status == "success"` and
   `amount >= intent.amount_kobo` before creating anything.
2. **Idempotent on the intent.** `FindByReferenceForUpdate` + status check inside
   the transaction. A replayed webhook finds `paid` and returns 200.
3. **Re-validate inside the transaction.** Property still `active`, still enough
   slots at the same `unit_price`. Price drift → refund, never silently charge
   the new price.
4. **One transaction.** Investment row + property counters + ledger + intent
   status + outbox event commit together, exactly like today's
   `CreateInvestment`.
5. **Refund is its own retryable job.** If `POST /refund` fails, the intent stays
   `pending` with `failure_reason='sold_out'`; the expiry sweep retries. Never
   mark `refunded` optimistically.
6. **No partial fulfilment.** Credits are not spendable (D2), so a purchase is
   always paid in full or not at all.

---

## 8. Phases

| # | Work | Size | Done when |
|---|---|---|---|
| **P1** | Migrations `000040`/`000041`, models, repositories, ledger accounts `2015`/`5000` + `CreditWallet` and its journals. | S | `go build ./...` clean; up/down round-trip; `CreditWallet` unit test posts a balanced journal and one `wallet_credits` row |
| **P2** | Paystack `InitializePayment` + `Refund`, `checkout_service`, `FulfillIntent`, routes, webhook routing. | M | local Paystack test-mode charge creates exactly one investment; replay credits nothing extra |
| **P3** | Close the top-up door: `/wallet/deposit` and `/callback` return 410 `deposits_disabled`; delete the credit path; admin credits endpoint. | S | any old client gets 410 with the code; no code path can raise `main_balance` except `CreditWallet` |
| **P4** | Expiry sweep, sold-out auto-refund, `charge.failed` handling, admin finance list of intents. | M | an expired intent and a sold-out race both end `refunded` with money back |
| **P5** | Off-plan `Subscribe` moved onto checkout; instalment collection (Phase 2 of the off-plan plan) uses `charge_authorization` with the saved authorization. | M | a down payment is paid by card, not from a balance |
| **P6** | Distribution auto-payout: `Distribution` credits 2015 payouts payable and a bulk transfer job pays banks; `earnings_balance` becomes a short-lived payable. Optional — keep manual withdrawal until volume justifies it. | M | a rental distribution reaches the investor's bank without a wallet step |
| **P7** | Docs: this file, `LICENCE_POSTURE.md` L1 updated with counsel's answer, crypto plan closed or re-scoped, frontend copy ("Credits" not "Wallet balance"). | S | no user-facing string promises a top-up |

P1–P4 are the actual risk removal; P5–P7 are follow-through.

---

## 9. Test checklist (local, before calling it done)

1. `POST /checkout/investments` twice with the same `idempotency_key` → one intent.
2. Pay with a Paystack test card → `paid`, one `investments` row, `units_sold`
   and `raised_amount` up by exactly the intent amount, ledger journal balances
   (DR 1010 / CR 2200), `payment_intents.investment_id` set.
3. Replay the webhook five times → still one investment, one journal.
4. Pay an intent after the last slot was sold → `refunded`, no investment row,
   no ledger entry, Paystack refund reference recorded.
5. Leave an intent unpaid past `expires_at` → `expired` by the sweep; paying it
   afterwards is still honoured if the slots are open (verify path) or refunded.
6. `POST /wallet/deposit` → 410 `deposits_disabled`; `main_balance` unchanged.
7. Admin grants a ₦5,000 bonus → credits up, `wallet_credits` row, ledger
   DR 5000 / CR 2010; user withdraws it → existing withdrawal flow pays out.
8. Nightly reconciliation passes with only credits/earnings/positions in the
   liability side; `sum(2010) == main_balance − locked_balance` still true.
9. `go test ./internal/services ./internal/handlers ./internal/dto` green.

---

## 10. Backward compatibility and data

- **Existing `wallets.main_balance`** becomes withdraw-only credits (D6). The
  `wallet_transactions` history is untouched; `type: "deposit"` rows stay as
  evidence.
- **Existing pending `payments` rows** with `channel='deposit'`: close them in a
  one-off script (`status='failed'`, reason `deposits_disabled`). Do not leave a
  pending deposit that a late webhook could credit.
- **`payments.channel` CHECK** stays `('deposit','withdrawal')` — deposits stop
  being created rather than gaining a new value.
- **No API version bump.** Removing `POST /wallet/deposit` is a breaking change
  in behaviour, not shape; the 410 plus the frontend copy is the migration.
- **Frontend** must stop calling `/wallet/deposit` and start calling
  `/checkout/investments` from the property page. Nothing else in the wallet UI
  changes (transactions list, withdrawal screen).

---

## 11. Risks and open questions

| Risk | Mitigation |
|---|---|
| **Oversell** between initialize and webhook | Re-validate slots inside the fulfilment transaction; auto-refund when full (D4/D5). |
| **Price change** while the user is paying | The intent stores `amount_kobo` at creation; fulfilment compares against the property's current unit price and refunds on drift instead of charging more. |
| **Refund API failure** | Intent stays `pending` with a reason and the sweep retries; no optimistic `refunded`. |
| **Chargeback / dispute** | Subscribe to `charge.dispute.*`; on `create`, freeze the investment and alert finance. Not in P1–P4 — add with the dispute runbook. |
| **Webhook replay** | Intent status check inside the transaction + unique `(provider, provider_reference)` index. |
| **KYC/limits** | Buying without a stored balance does not remove AML duties; the existing risk rules on withdrawals stay, and first-purchase limits are a product decision, not part of this plan. |
| **SEC product gate (L2)** | Unchanged and still blocks marketing the product publicly. This plan removes the CBN e-money question, not the SEC one. |

**Open questions for counsel/founders**

1. Are bonus credits (withdraw-only) acceptable to describe as "credits" rather
   than "wallet balance"? Wording matters more than the code here.
2. Do we want `2015 refunds payable` to be paid out automatically within N days,
   or left to the user to request? Automating is safer regulatorily.
3. Off-plan instalments: is collecting future instalments by saved card
   authorization acceptable, or must each instalment be a fresh checkout?
4. Do we keep `earnings_balance` at all after P6, or pay every distribution
   straight to bank and drop the column later?

---

## 12. Out of scope

- Crypto (see `CRYPTO_PAYMENTS_SEPOLIA_PLAN.md` §10 — it must be re-scoped or
  dropped; a crypto rail that credits a wallet is the same problem with a worse
  licence).
- Multi-currency.
- Spendable credits / loyalty redemption.
- A second PSP (Flutterwave) — the `payments.Provider` interface already allows
  it; nothing here blocks it.
