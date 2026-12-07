# Off-plan: money flow, disclosure and cancellation plan

Status: **P0 and P1 are built** (P0: disclosed total cost + fee copy read from
`GET /offplan/fees`; P1: migration `000038`, schedule + terms snapshot — see §8).
P2–P5 below are still proposal. Where something is already shipped it is marked
*live*.
Companion documents: `docs/FEE_MODEL_ROADMAP.md` (fee codes, revenue accounts)
and `docs/compliance/LICENCE_POSTURE.md`.

---

## 1. What happens today (verified against the code)

A ₦100m unit on a 20% down-payment plan:

| Step | Amount | Ledger posting |
|---|---|---|
| Unit price (finish type chosen) | ₦100,000,000 | — |
| Down payment (20%) | ₦20,000,000 | `DR 2010 wallet` / `CR 2200 property position` |
| Subscription fee (2% **of the down payment**) | ₦400,000 | `DR 2010 wallet` / `CR 3000 fee revenue` |
| Total debited at subscription | ₦20,400,000 | one locked transaction, two journals |
| Remaining balance | ₦80,000,000 | **no schedule exists** |

Facts that matter, and that the product copy should not obscure:

1. **The fee basis is the down payment, not the unit price.** 2% of ₦20m is
   ₦400k — but that is 0.4% of the unit price. "2% subscription fee" read next
   to "₦100m unit" invites a customer to expect ₦2m. Say both numbers in the
   disclosure: *"2% of your ₦20m down payment = ₦400,000 (0.4% of the unit
   price)"*.
2. **Instalments are never collected.** `offplan_subscriptions` has no schedule
   rows, no due dates and no scheduler; after the down payment the subscription
   simply sits `active`. The platform's real off-plan income today is one fee,
   once, per subscription.
3. **The advertised 15% termination fee had no mechanism — and is gone (P0).**
   It existed only in `propvest-app/src/features/offplan/OffPlan.jsx`;
   `offplan_service.go` states cancellation is out of scope. The sentence and
   its worked example are deleted, the terms now say no termination fee is
   charged, and the copy says plainly that a missed instalment does not cancel
   the subscription.
4. **15% of the unit price is ~74% of everything the buyer has paid**
   (₦15m against ₦20.4m). If the copy means 15% of the down payment, say so —
   the ambiguity is the exposure, whichever number was intended.

### Why (3) is a compliance problem, not a copy problem

An advertised charge that cannot be applied is a **misleading representation of
price and terms**. Under the FCCPA 2018 (consumer-protection part: unfair
practices, misleading representations, unfair contract terms) a term that
misstates the cost of exiting is exactly the kind of term a regulator can void
and a customer can complain about — and the complaint arrives at the moment the
customer wants their money back, which is the worst possible time. It is also a
disclosure defect if the plan is characterised as an investment contract
(see §7).

There are only two honest options: **implement cancellation**, or **delete the
sentence**. This plan implements it on terms that are defensible.

---

## 2. Three principles the design must satisfy

1. **Disclosed before money moves, frozen afterwards.** The customer sees unit
   price, down payment, fee, remaining balance, instalment schedule and the
   cancellation formula *before* confirming. The subscription stores a
   versioned snapshot of those terms, so a later pricing change cannot reach
   back into an existing contract.
2. **Every charge is a journal in the same transaction.** No fee exists unless
   it has a `fee_rules` row, a `ref`, and a balanced posting in the transaction
   that moved the money. (Already true for subscription fees — *live*.)
3. **A cancellation charge is a pre-estimate of loss, never a penalty.** The
   number must be traceable to costs actually incurred (allocation,
   documentation, developer commitment, admin), and the customer keeps the rest
   on a stated timeline.

---

## 3. Data model to add (migration `000038`)

`000038` ships the first three rows below (*live*); the cancellation rows land with
their writer, so the schema never holds columns nothing fills.

| Table / column | Purpose |
|---|---|
| `offplan_plans` (new) — **live** | The **only** plan store: `project_id`, `plan_id`, `label`, `months`, `grace_days`, `rate_pct`, `is_active`. `000038` copies the old `offplan_projects.plans` JSONB into it and **drops that column**, so the plan the UI renders and the plan the schedule is generated from are the same row. A schedule cannot be generated from a label like `"12m"`. `rate_pct` is the old JSONB's rate, kept only so `000038`'s rollback can rebuild that JSONB; nothing charges or displays it. The down payment is *not* per plan: `offplan_projects.down_pct` is the requirement, the number shown to the customer and the fee's basis. |
| `offplan_instalments` (new) — **live** | `id`, `subscription_id`, `seq` (1..n), `due_date` (plain `DATE`), `amount_due_kobo`, `amount_paid_kobo`, `late_fee_kobo`, `status` (`pending`/`paid`/`partial`/`waived`/`cancelled`), `paid_at`, `wallet_txn_id`. **`UNIQUE (subscription_id, seq)`** — that index is the idempotency guarantee for the scheduler. |
| `offplan_subscriptions` + — **live** | `terms_version`, `terms_snapshot JSONB`: the disclosure frozen at signature (unit price, finish type, plan, down payment, the exact fee rule row that was applied, balance and the full schedule). |
| `offplan_subscriptions` + — *P4* | `cancelled_at`, `refunded_kobo`, `cancellation_fee_kobo`, `cancellation_reason`. |
| `offplan_cancellations` (new) — *P4* | Append-only record of each cancellation: who, when, computed fee, refund, approver, statement reference. |
| `fee_rules` + — *P3/P4* | `cancellation_fee` (account `3600`), `late_fee` (account `3600`), both **inactive on seed** so nothing can be charged until the scheduler and the copy exist. |

Do **not** add a `deposit_fee` rule (§10).

---

## 4. Journals (exact, per event)

| Event | Posting |
|---|---|
| Subscribe | `DR 2010 total` / `CR 2200 down` / `CR 3000 fee` — *live* |
| Instalment paid | `DR 2010 amount` / `CR 2200 amount` |
| Late fee (after grace) | `DR 2010 fee` / `CR 3600 fee` |
| Cancel, refund part | `DR 2200 paid` / `CR 2010 refund` / `CR 3600 cancellation fee` |
| Developer remittance (only when milestones are earned) | `DR 2200` / `CR 2210 developer payable`, then `DR 2210` / `CR 1010` on payment |

Two constraints on the table above:

- **Never remit the down payment to the developer before the buyer has a
  contract with them and title/milestone evidence exists.** Until then the
  money is customer money sitting in `2200`; remitting early turns a custody
  balance into unsecured counterparty exposure and leaves nothing to refund
  from when a project stalls.
- **Refunds come out of `2200` for that subscription only.** A cancellation on
  one subscription must never be funded from another buyer's down payment. If
  `2200` for that subscription is short (because money was remitted), the refund
  is a platform liability, not a customer-funded one — surface it as a
  reconciliation alert rather than silently blocking the refund.

---

## 5. Cancellation rules (the fair version)

```
fee   = clamp( pct(elapsed) × amount_paid , floor_cost , cap )
refund = amount_paid − fee
```

- **Basis is amounts actually paid**, never the unit price.
- **`pct` declines with progress**, e.g. 0% within the cooling-off window,
  5% after allocation, 7.5% after 25% of instalments, 10% after 50%. A single
  flat percentage rewards cancelling early and punishes those furthest in —
  backwards from any real cost.
- **`floor_cost`** covers documented fixed costs (allocation, documentation,
  developer reservation) and must be listed in the terms as an amount.
- **`cap`** is a hard ceiling in `fee_rules.cancellation_fee`, and the terms
  quote the ceiling so no future edit can surprise a signed customer.
- **Cooling-off:** 7 days from subscription, full refund less the actual
  payment-channel cost (₦0 on bank transfer). This is the cheapest
  consumer-protection feature to build and the most convincing in a complaint.
- **Timeline:** cancellation approved → wallet credited within 24 hours, bank
  payout within 14 days, with a written statement showing paid / fee / refund.
- **Confirmation screen:** before the customer confirms, show the computed
  refund for *their* subscription ("You will receive ₦X of ₦Y paid"). A fee the
  customer can see before committing is a term; a fee they discover afterwards
  is a dispute.
- **No fee if the platform or developer cancels**, or if the project misses a
  contractual completion date — those are the buyer's protections and should be
  stated in the same paragraph.

---

## 6. Instalment collection

1. **Generate the schedule at subscribe** (from `offplan_plans`), store it, and
   return it in the subscription response so the UI shows real dates. *(live in
   P1: rows are created in the same transaction as the wallet debit, so a
   subscription never exists without the schedule it was disclosed with.)*
2. **Manual payment first** (`POST /offplan/subscriptions/:id/instalments/:seq/pay`),
   idempotent on `(subscription_id, seq)`. This makes the product honest before
   any scheduler exists.
3. **Scheduler (worker) later**: select due, unpaid rows `FOR UPDATE SKIP
   LOCKED`, debit the wallet only if the balance covers it, retry with backoff,
   notify at T-7 / T-0 / T+grace.
4. **Late fee only after the grace period**, and only if the platform actually
   attempted the debit or the customer had funds and did not pay. Charging for a
   collection the platform never attempted is indefensible.
5. **Auto-debit requires a separate, explicit, revocable mandate.** A wallet
   balance is not consent to take money from a linked card or bank account.
6. **Partial payments** allocate to the oldest unpaid instalment first; never
   skip ahead to avoid a late fee.

---

## 7. Regulatory and disclosure checklist

Not legal advice — these are the questions to put in front of counsel, and the
product behaviour that makes the answers easy.

| Area | Requirement | What we do |
|---|---|---|
| **Characterisation** (SEC / ISA in force) | Fractional real-estate and off-plan interests can be an investment contract or a collective investment scheme. Marketing a *return* before the characterisation is settled is the risk. | Get a written position before any yield language ships. If it is a security: disclosure document, registered platform, and fee changes that stay consistent with the disclosed terms. |
| **Consumer terms** (FCCPA 2018) | Price and terms in plain language, before purchase; no misleading representation; unfair terms are void. | Terms snapshot per subscription, total-cost table priced by the server, schedule (dates, amounts, instalment count) quoted from the same generator that stores it, no "15%" that cannot be applied, no interest that is never charged. |
| **Customer funds** (CBN posture) | Customer money segregated from platform operating money; platform earns only what it has charged. | Already true: `1000` receives only swept fees (`SweepFees`), user money stays in `2010/2100/2020/2200`. Keep it that way when adding instalments and refunds. |
| **Charges** | Charges must be disclosed, applied prospectively, and tied to a service. | `fee_rules` edit is audited, applies to the next charge only, and never retroactively to a signed subscription. |
| **Data** (NDPA 2023) | Statements, consent and mandate records retained. | Consent/terms versions stored on the subscription; statements retrievable per subscription. |
| **Redress** | A complaints path a regulator can see. | Cancellation disputes get an acknowledgement inside 48h and a written outcome; the fee formula is the defence. |

Also: **fees are recognised when charged, not when swept.** `SweepFees` moves
cash, it does not create revenue — so `FeeReport` and the P&L must both read the
revenue accounts, and an off-plan fee must appear in `recent_charges`
(the report now unions `offplan_subscriptions` in so it does).

---

## 8. Phases

| Phase | Work | Risk |
|---|---|---|
| **P0 — done** | 15% sentence and its worked example deleted; total-cost table (unit price, down payment, fee with its share of the price, balance, total) on the product screen. Every amount comes from `GET /offplan/projects/:id/quote`, which prices the selection with the same code Subscribe debits with (one `priceFor` path), and the rate label comes from `GET /offplan/fees`. No interest is shown or charged: the schedule splits the balance exactly, and the T&C quote the first/last due dates, instalment count and the plan's own grace days. | Zero code risk, removed the exposure immediately. |
| **P1 — done** | `000038`: `offplan_plans`, `offplan_instalments`, terms snapshot; the schedule is generated and stored at subscribe and returned by subscribe + list. | Display-only; no money moves. Shipped: the split is exact (`sum(rows) == balance`, remainder on the earliest rows), due dates are month-end clamped, and a ₦0 instalment is never scheduled. |
| **P2** | Manual instalment payment endpoint, idempotent, with late fee **inactive**. | First real collection path. |
| **P3** | Worker scheduler, notifications, grace period, activate `late_fee`. | Highest operational risk — needs `FOR UPDATE SKIP LOCKED` and a duplicate-key test. |
| **P4** | `POST /offplan/subscriptions/:id/cancel` with the §5 formula, refund journal, statement, `cancellation_fee` rule. | Must be tested against every `pct` band and the cooling-off window. |
| **P5** | Auto-debit with an explicit mandate and revocation. | Only after P3 has run clean for a full cycle. |

Each phase ends with: `go build ./...`, `go vet ./...`, focused service tests,
and a reconciliation run proving `assets == liability + revenue`.

---

## 9. What must not ship

- A cancellation fee above a documented cost estimate, or one quoted as a
  percentage of the unit price.
- A fee that changes after signature without a notice period.
- Keeping the deposit when the **developer** fails to deliver — that loss is the
  developer's, not the buyer's.
- A late fee where the platform never attempted collection.
- An instalment debit without a stored schedule row and an idempotency key.
- Any off-plan money reaching `1000` (operating cash) except a fee that has been
  charged and is being swept.

## 10. Deposit fee — no

A deposit fee charges the customer for the act of giving the platform money. It
has no marginal cost on bank transfer, it is the first number a new user sees,
and it is the easiest charge to characterise as an unfair term (banks themselves
are not permitted to charge for receiving deposits). It also competes with the
fee that already exists: money in → money out is where a withdrawal fee is
legitimate, because a payment actually leaves.

If channel cost ever has to be recovered, charge it as a **pass-through
processing fee on the costly channel only** (card/instant), as a separate
receipt line, never by shrinking the credited amount, and waived above a
threshold. Revenue belongs on withdrawals, origination, AUM and exit.
