# Admin & Developer portals — build plan

Status: **plan, not started** (both portal UIs exist; one is mostly wired, the other is a demo).
Written 28 Nov 2026.

Companion docs: `DEVELOPER_PORTAL_PARITY_PLAN.md` (developer detail and rationale),
`MILESTONE_7_ADMINISTRATION_MODULE.md` (how the admin backend was built),
`FEE_MODEL_ROADMAP.md` (fees, referenced in Part 5).

## In one page

Two back-office products, one backend:

| Portal | Who | What it is for |
|---|---|---|
| **Admin** (`/admin`) | our own staff | run the platform: users, KYC, properties, money, risk, privacy, support |
| **Developer** (`/developer`) | property partners | list property, upload documents, watch funding, answer review requests |

Where things stand today:

- **Admin UI is ~80% real.** 10 of its 12 tabs call live endpoints (`/admin/dashboard`,
  `/admin/users`, `/admin/kyc`, `/admin/properties`, `/admin/finance`, `/admin/investments`,
  `/admin/risk`, `/admin/privacy`, `/admin/support`, `/admin/health` + audit exports).
  The two that are not real — **Staff** and **Roles** — are labelled demo in the UI and have
  no backend at all.
- **Developer UI is 0% real.** Every number, document and submission in
  `DeveloperPortal.jsx` is sample data; the listing wizard now says plainly that nothing was
  saved. `/developer` is gated by sign-in only, so any investor can open it.
- **The blocker is data, not screens.** The database cannot say which listings belong to
  which developer (no owner column, no developer/organisation table), and a listing has no
  review lifecycle — only `draft → live`. Until that exists, no developer screen can be
  wired honestly.

So the build order is: **ownership + lifecycle → developer API → developer UI → admin review
queue → admin's missing tabs.** Anything else is decoration.

---

## Part 1 — Admin portal

### 1A. Features already defined in the app (the 12 tabs)

| Tab | What it does today | Backend | Left to do |
|---|---|---|---|
| Overview | live metrics: users, new this month, KYC pending, properties, investments, platform balance | ✅ `GET /admin/dashboard` | month-on-month trend, per-product breakdown |
| Users | list, detail, edit, suspend/activate, force password reset, logout all sessions, KYC decision | ✅ `/admin/users*` | bulk actions, CSV export, audited impersonation |
| KYC | review queue, PII-safe list, full BVN/NIN on one audited detail screen, screening record | ✅ `/admin/kyc*` | queue aging, assignment, "why pending" reasons |
| Properties | CRUD, images, documents, cover image, publish | ✅ `/admin/properties*` | review states (see Part 3), developer owner, per-listing money summary |
| Finance | live fee rules (read-only), sweep, settlements, settlement import, reconciliation + run | ✅ `/admin/finance*` | in-app fee-rule editor (PATCH exists, no UI), revenue by fee code, payout/refund desk |
| Investments | all investments, platform metrics, investors per property | ✅ `/admin/investments*` | distribution runs, exit/sale settlement screens |
| Risk & AML | alert queue + triage, manual flag, rule toggles/thresholds, screening history, re-screen reminders, STR/CTR filing | ✅ `/admin/risk*` | alert SLA clock, rule dry-run |
| Privacy | consents, suppression list, export jobs + re-issue, erasure approve/cancel, policy versions | ✅ `/admin/privacy*` | DSAR aging clock |
| Support | ticket queue, detail, reply, status | ✅ `/admin/support/tickets*` | assignment, canned replies, attachments |
| Compliance | system + queue health, audit log search, audit CSV export | ✅ `/admin/health*`, `/admin/audit-logs*` | uptime history, scheduled reports |
| Staff | manager / accountant / customer-care views | ❌ **demo** | decide whether this exists at all (see 1B.7) |
| Roles | staff roster, permission matrix, add staff | ❌ **demo** | matches 1B.7 |

Two cross-cutting issues worth fixing while we are in here:

1. ~~**Silent demo fallbacks on money screens.**~~ **Fixed for money (Phase 0).** Every
   money read in `adminService` (dashboard, fees, sweep, settlements, reconciliation,
   ledger, payments, investments, reports) now has no `fallbackData`, so a failure raises
   and the Finance tab says "unknown" instead of showing a figure. The hard-coded
   `USERS_FALLBACK` list (which displays wallet balances) is still there — Users tab, not
   money; it should go the same way.
2. ~~**No client-side role gate.**~~ **Fixed (Phase 0).** `RequireAuth` takes a `roles`
   allow-list, resolves the role from `GET /users/me` and fails closed (unknown role or a
   failed profile call renders nothing). `/admin` requires `admin`/`super_admin`;
   `/developer` requires `developer`/`admin`/`super_admin`.

### 1B. Proposed admin features (not in the app yet)

Ordered by value per unit of work:

1. **Developer directory & verification** (M) — approve a property company, store its
   registration/contact/verification state, suspend it. Required by the developer portal;
   without it "verified developer" stays a chip with nothing behind it.
2. **Property submission review queue** (M) — filter listings by
   `submitted / in_review / changes_requested / approved`, open one, request changes with a
   required reason, approve, then publish. This is the admin half of the developer listing flow.
3. **Off-plan project & plan editor** (M) — off-plan projects and plans are currently
   seeded by migration `000027` and cannot be created or edited without SQL. Product cannot
   launch a new off-plan project today without a deploy.
4. **Revenue by fee code + new fee accounts** (M) — `SweepFees`/`FeeReport` only sum
   accounts 3000 + 3100; every new fee in Part 5 needs its own account and a line in the report.
5. **Payments / refund desk** (L) — search by reference across wallet, off-plan and sale
   flows; refund or void with a second approval and an audit record. Support currently has no
   safe way to reverse a wrong charge.
6. **Audited impersonation** (S) — "view as this user", read-only, logged with actor,
   subject, reason and time. The UI already fakes this locally.
7. **Staff accounts + permission matrix** (M) — real `staff` rows, per-area permissions,
   invite/deactivate. Only worth building if staff will not simply share admin logins; today
   the five fixed roles (`investor/developer/staff/admin/super_admin`) are enough for a
   small team, and `staff` already works for the support queue.
8. **Platform settings screen** (S–M) — launch-policy flags, `grace_days`, minimum
   investment, feature toggles. These currently live in env vars and DB seeds; every change
   is a redeploy.
9. **Broadcast history + delivery stats** (S) — `/admin/messaging/send` exists but nothing
   reads back what was sent, to whom, and whether it failed.
10. **Distribution runs** (L) — rent → per-investor wallet credits with preview, approval,
    reversal and statements. Biggest money feature still missing; also the most dangerous, so
    it needs a dry-run preview and a hard cap before it ships.

---

## Part 2 — Developer portal

**Backend status (Phase 2 started).** These routes are live, gated by `Auth` + `RequireDeveloper`:

| Route | What it does |
|---|---|
| `GET /api/v1/developer/profile` | the organisation owned by the signed-in account, plus `can_submit_listings` |
| `GET /api/v1/developer/properties` | own listings in **every** status (drafts and review states included) |
| `GET /api/v1/developer/properties/:id` | own listing detail, with the status history a reviewer's reason lives in |
| `POST /api/v1/developer/properties` | create a draft owned by the organisation |
| `PATCH /api/v1/developer/properties/:id` | correct a draft or a listing returned for changes (no platform flags in the body) |
| `POST /api/v1/developer/properties/:id/submit` | draft / changes_requested → submitted, with an optional note; refused — naming what is missing — until the title document, survey plan and building approval are attached |
| `POST /api/v1/developer/properties/:id/withdraw` | submitted / changes_requested / rejected → draft, out of the review queue |
| `POST /api/v1/developer/properties/:id/documents` | upload a private evidence file (title, survey plan, building approval…); no `is_public` field, and nothing may be added while the listing is queued |

The owner is resolved from the token's user on every call (`uq_developers_user`), so no route accepts a
developer id from a path or body; a listing owned by someone else answers **404**, not 403, so the portal
cannot be used to discover other partners' listings. Creating and submitting require a `verified`
organisation, and a submitted listing cannot set `verified`/`featured`/`trending` — the service forces
them off, and the portal's edit body has no field for them at all. A listing is editable only while it
is a draft or was returned for changes: once submitted it is frozen so the reviewer decides on the
version that was sent. The portal screens themselves are still demo data; wiring them is Phase 4.

### 2A. Features already defined in the app (all demo data)

| Screen | What it defines | Reality |
|---|---|---|
| Overview | org name + "verified" chip, listed count, total pooled, investor count, property cards with funding bars | static `DEV_PROPS` |
| Listing wizard, step 1 | name, location, price, type, description | local state only |
| Listing wizard, step 2 | finished vs off-plan; off-plan adds completion date + agreement + architectural prototype | local state only; "uploads" are booleans |
| Listing wizard, step 3 | 3 required documents (title, survey plan, building approval) + 2 optional (deed, EIA), submission summary | local state only; submit ends in an honest "not submitted" screen |
| Property detail | investors, pooled, monthly rent, distributed, target/remaining, SPV, occupancy | sample values |
| Co-investors tab | "anonymised" subscriber table with names and stakes | sample names — must never be wired to real investor data |
| Documents tab | per-document status, View/Upload buttons, NDPA compliance note | sample values |
| Access | `/developer` behind sign-in | frontend gates by role now (Phase 0 `RequireAuth roles`), and the Phase 2 API routes refuse anyone without the `developer` role |

The screens themselves are a good spec: the wizard's required-document list and the
aggregate-vs-identity split are worth keeping. The sample subscriber table is the one part
to delete, not wire.

### 2B. Proposed developer features

1. **Owned listing CRUD with draft save/resume** (M) — create, edit, delete own drafts;
   resume where you left off. Everything else depends on this.
2. **Real document upload** (M) — multipart, type/size allowlist, private storage, scan,
   per-document status and replace. The wizard's toggles become real files.
3. **Submission checklist / readiness score** (S) — exactly which fields and documents are
   missing and why each is required. Cheap, and it removes most support tickets.
4. **Review timeline + change-request thread** (M) — one durable conversation per
   submission with owner, due date and history; this is what "request changes" means in practice.
5. **Funding & milestone reporting** (M) — separate pledged / paid / settled / distributed
   instead of one "pooled" number, plus milestone evidence and investor updates.
6. **Statements and exports** (S) — downloadable owned-property report with aggregates only,
   no investor PII.
7. **Document expiry reminders** (M) — title, insurance and approvals expire; alert before
   they lapse and keep the evidence history.
8. **Organisation / team roles** (L) — only when a partner company genuinely needs several
   logins. Model membership properly; do not share one account.

---

## Part 3 — Shared foundation (build this first)

1. **Ownership.** Add `properties.developer_id` (nullable) and a `developers` table
   (organisation, contact, verification state, tier). Decide explicitly what happens to the
   listings that already exist — platform-owned, or assigned through an audited admin action.
2. **Lifecycle.** Extend property status beyond `draft / active / funded / completed` with
   `submitted / in_review / changes_requested / approved / rejected`, with server-side
   transition validation. `property_status_history` already exists — use it for every move.
   Developers may never write status directly.
   **Landed (Phase 1):** migration `000039` widens the status CHECK constraints and
   `models.ValidatePropertyTransition` is the only transition table (moves listed below).
   Existing listings stay platform-owned (`properties.developer_id IS NULL`).
3. **Authorisation.** `RequireRole("developer")` on the new route group, ownership scoping in
   the repository (never from the request body), `super_admin` for role changes (already true).
   The client-side gate in `RequireAuth` is done.
4. **Audit + notify.** Every review/finance decision writes an audit row (service exists) and
   emits a notification (worker exists). No exceptions.
5. **One money path.** Both portals read the same aggregates the investor app reads
   (`offplanService.priceFor`, ledger accounts). No second implementation of pricing in a portal.

---

### Lifecycle moves (as implemented in `models/property_lifecycle.go`)

| From | Allowed next |
|---|---|
| `draft` | `submitted`; `active` (platform-owned publish, existing admin path) |
| `submitted` | `in_review`; `changes_requested`; `rejected`; `draft` (withdrawn) |
| `in_review` | `approved`; `changes_requested`; `rejected` |
| `changes_requested` | `submitted`; `draft` |
| `approved` | `active` |
| `rejected` | `draft` |
| `active` | `funded`; `completed` |
| `funded` | `completed` |
| `completed` | — (terminal) |

Only `active`, `funded` and `completed` are public (`models.PublicPropertyStatuses()`, used by
the repository's public queries), so a listing in review cannot appear as an opportunity.

## Part 4 — Build order

| Phase | Work | Size | Depends on |
|---|---|---|---|
| 0 | Close open doors: role gates in the UI (`/admin`, `/developer`) ✅, remove demo fallbacks from admin money screens ✅, decide ownership of existing listings (open) | S (1–2 days) | — |
| 1 | Ownership + lifecycle schema: migrations (guarded down), backfill per Phase 0 decision, transition rules, tests — **schema, transition table and tests landed (migration 000039); repository ownership scoping and the developer API are Phase 2** | M–L (1 week) | 0 |
| 2 | Developer API: profile, dashboard, listings CRUD, submit, documents; ownership-isolation tests (developer A cannot read B) — **started: `/api/v1/developer/{profile,properties}` live (list/get own listings, create draft, submit for review), owner always from the token, isolation tests in `internal/services/developer_service_test.go`; update/withdraw, private document upload and admin owner-assignment have landed; the dashboard aggregate remains** | M–L (1–2 weeks) | 1 |
| 3 | Admin review: verification queue, submission queue, approve / reject / request changes with reasons, notifications — **landed except notifications: `GET /admin/developers` + `POST /admin/developers/:id/verification`, `POST /admin/properties/:id/review` (submitted → in_review → decided, reason required), `PATCH /admin/properties/:id/owner`; the queue itself is `GET /admin/properties?status=submitted`, every verification change and listing decision notifies the developer's account through the existing notification service, and a submission notifies the admins so the queue does not fill silently** | M (3–5 days) | 1 |
| 4 | Developer portal UI: replace every sample value with API state (loading / empty / forbidden / pending / changes / rejected), real uploads | M–L (1 week) | 2, 3 |
| 5 | Admin gaps in value order: off-plan project editor → property review filters → fee-code revenue → settings → broadcast history → impersonation | M (1 week) | 3 |
| 6 | Reporting: distributions, statements, DSAR/SLA clocks | L (1–2 weeks) | 5 |

Rules of thumb: nothing in Phase 4 before Phase 2; nothing wired before Phase 1; Phase 5
items are independent and can be resequenced by business need. Phases 0 and 1 are the only
ones that block everything else.

---

## Part 5 — Fees in one page

### What the platform charges today (3 fees)

| Fee | Customer pays | Example | Configured in |
|---|---|---|---|
| **Withdrawal fee** | 0.5%, capped at ₦5,000, per payout | ₦500,000 out → ₦2,500 fee | `fee_rules.withdrawal_transaction_fee` → account `3000` |
| **Off-plan subscription fee** | 2% of the down payment | ₦900,000 down → ₦18,000 fee | `fee_rules.offplan_subscription_fee` → account `3000` |
| **Performance fee** | 12.5% of profit only (allowed band 10–15%) | ₦100,000 profit → ₦12,500 fee | `fee_rules.performance_fee_default` → account `3100` |

All three are editable at runtime via `PATCH /admin/finance/fees/:code`, audited, and read
fresh on every charge — no restart, no stale copies.

### Proposed fees, in plain words

| Fee | What it means in one line | Verdict |
|---|---|---|
| **Late instalment fee** | a small flat + daily charge when an off-plan payment is overdue, capped | **Build first.** The schedule exists and nothing collects against it; it is small, self-contained and protects the plan from silent default. |
| **Cancellation fee** | a declining percentage of what the customer actually paid, if they walk away | **Build second.** The app once advertised "15%"; today there is no cancel endpoint at all, so either this exists or the claim must go. Cap well under 15%, charge on amounts paid, refund the rest on a stated timeline. |
| **Origination fee** | a cut taken when someone invests | **Build third.** Trivial to implement, but it immediately reduces investor returns; only defensible with a clearly lower headline. |
| **Management / AUM fee** | a monthly slice of position value | **Later.** Needs accrual accounting and an approved annual rate stored per property; do not debit wallets for it. |
| **Exit / transfer fee** | a fee when an investor sells out | **Later.** Only meaningful once secondary transfers actually complete; fix the rate at listing time. |
| **Document / KYC re-verification fee** | charging to re-check documents | **Later, low priority.** Rarely worth the friction. |
| **Deposit fee** | charging people to put money in | **Never.** It taxes the top of the funnel; every other decision gets harder after it. |

Whatever is chosen: new fee → new `fee_rules` code → its own revenue account → add it to
`SweepFees` and `FeeReport`, or the money exists in the ledger and nowhere in the report.

---

## Decisions needed before Phase 1

1. **Who owns the listings that already exist?** Platform-owned, or assigned to developers
   through an audited admin action. Do not guess ownership in a migration.
2. **Is `developer` self-serve or invited?** This decides whether the verification queue is a
   signup approval or a partner-onboarding form.
3. **Staff accounts: build them or not?** Keep five fixed roles and treat `staff` as support
   only, or invest in a real permission matrix. The two demo tabs should be deleted rather
   than left in place if the answer is "not yet".
4. **Off-plan admin editor before or after the developer portal?** It is the fastest way for
   the business to add a product without a deploy.
5. **`grace_days` for the late fee** — 0 keeps the current "no grace period" copy honest.
6. **Cancellation fee** — implement the declining schedule, or delete the 15% claim.
