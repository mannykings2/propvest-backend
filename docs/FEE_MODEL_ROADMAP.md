# Fee model roadmap

Status: **decision log / not yet implemented** (except the withdrawal and
off-plan fees, which are live and admin-editable — see below).

## Live today

| Fee | Where the number lives | Default | Ledger account |
|---|---|---|---|
| Withdrawal transaction fee | `fee_rules.withdrawal_transaction_fee` | 0.5% capped at ₦5,000 (`rate_bp = 50`, `cap_kobo = 500000`) | `3000` |
| Off-plan subscription fee | `fee_rules.offplan_subscription_fee` | 2% of the down payment (`rate_bp = 200`) | `3000` |
| Performance fee | `fee_rules.performance_fee_default` (+ per-product override) | 12.5%, band 10–15% | `3100` |

Both transaction rates and the withdrawal cap are editable at runtime:

```
PATCH /api/v1/admin/finance/fees/:code
{ "rate_bp": 50, "cap_kobo": 500000 }   // basis points; 50 = 0.5%
{ "clear_cap": true }                   // remove the cap
```

Every edit is audited (`fee_rule.updated`) with before/after values. The engine
reads `fee_rules` on each charge with no in-process cache, so the new number is
live for the next request on every replica — a cached rule that survives a
pricing change on a second instance is how two users get charged differently in
the same minute. `GET /api/v1/admin/finance/fees` returns the active rules for
the admin UI, so the front-end copy should read from that instead of hard-coding
"1% capped at ₦2,000".

## Decided direction for new fees (not built yet)

Put every new fee in `fee_rules` with its own code and give each its own
revenue account instead of reusing `3000`. Otherwise `GET
/admin/finance/fees` stops being a real revenue report and the performance-fee
path stays invisible.

| Stream | Fee-rule code | Revenue account | Basis |
|---|---|---|---|
| Origination (investment entry) | `origination_fee` | `3200` Origination revenue | investment principal |
| Exit / secondary transfer | `exit_fee` | `3200` (or `3400`) | completed transfer proceeds |
| AUM / custody | `management_fee` | `3300` Management revenue | monthly position value |
| Off-plan late instalment | `late_fee` | `3600` Late-fee revenue | overdue instalment (flat + daily) |
| Off-plan cancellation | `cancellation_fee` | `3600` | collected-to-date, capped |
| Deposit fee | `deposit_fee` | `3500` Deposit revenue | deposit amount |

The chart must gain those accounts in `models/ledger.go` and
`chartOfAccounts` first; `EnsureChartOfAccounts` re-seeds names/types on boot,
so adding a row is enough. `SweepFees` and `FeeReport` currently sum `3000` +
`3100` explicitly and must be extended to the new codes at the same time, or
new revenue will exist in the books but not in the admin report or the sweep.

## Implementation notes per stream

### Origination / platform fee on investment
Charge at `POST /investments`: fee = `feeFromRule(origination_fee, amount)`,
debited from the wallet in the same DB transaction, posted `DR 2010 / CR 3200`.
Return `fee_kobo` + `net_invested_kobo` in the response so the UI can show
"you invested ₦X, fee ₦Y, units bought on ₦X−Y". Never let the fee exceed the
minimum investment, or a small ticket becomes zero units.

### Exit / secondary transfer fee
Charge on **completion** of a trigger-sale or secondary transfer, never on the
vote. The unit transfer writes the buyer's debit and seller's credit; the fee
line comes off the seller's gross (`DR 2200 seller / CR 3200 fee / CR
2010 seller proceeds`). Put the rate in the sale offer the seller accepts, so
the number is fixed at listing time and cannot move before settlement.

### AUM / custody fee
Monthly accrual per position, not per user: accrue `position_value × rate/12`
into an accrued-revenue liability (`2350 Accrued management fee`), then deduct
it at the next distribution and move it to `3300`. Never debit a wallet for it —
a user with no distribution would be pushed to a zero or negative balance.
Disclose the annual rate per property in the product terms, and store the rate
on the property so it cannot be changed retroactively.

### Late instalment fee
Flat + daily: `min(flat + daily × days_late, cap_pct × instalment)`. Needs the
instalment schedule table and the auto-debit scheduler that Phase 2 left out.
Charge on the scheduled debit, post `DR 2010 / CR 3600`, and expose a
grace-period field per plan.

### Off-plan cancellation (the advertised 15%)
The 15% appears in `OffPlan.jsx`; `offplan_service.go` has no cancel endpoint.
Either implement it or remove the copy — see
[`OFFPLAN_LIFECYCLE_PLAN.md`](./OFFPLAN_LIFECYCLE_PLAN.md) for the full design.
Short version: charge on **amounts paid**, never on the unit price, with a
declining cost-based percentage and a hard ceiling well under 15%; refund the
rest on a stated timeline; store the terms version and the fee snapshot on the
subscription so the customer keeps the deal they agreed to.

### Deposit fee — decided: **do not charge one**
A deposit fee taxes the one action the business needs most (funding a wallet),
has no marginal cost to recover on bank transfer, and is the single easiest
charge to argue is an unfair term. If payment-channel cost ever needs covering,
charge it as a pass-through **processing fee on that channel only**, as a
separate line on the receipt and never by silently shrinking the credited
amount: `DR 1010 gross / CR 2010 net / CR 3500 fee`. Revenue belongs on
withdrawals, origination, AUM and exit — where the platform has actually done
work. Rationale in [`OFFPLAN_LIFECYCLE_PLAN.md`](./OFFPLAN_LIFECYCLE_PLAN.md#10-deposit-fee--no).

### Developer-side fees
Listing/submission fee (flat, paid before review), 1–3% success fee on capital
raised (charged on the funded amount at close, posted to a developer revenue
account), paid featured placement (time-boxed, `featured_until` column), and a
paid analytics subscription (billing outside the ledger, or a monthly invoice
row). The success fee is the only one that scales with value; the listing fee is
the one that filters spam.
