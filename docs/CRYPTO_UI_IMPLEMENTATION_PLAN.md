# Crypto deposit UI — implementation plan

Status: **plan only, nothing built.** The backend shipped C1/C2 (see
`docs/CRYPTO_PAYMENTS_SEPOLIA_PLAN.md`); this document covers the frontend half
of C4 plus the admin queue that C5 mentions.

Target: `propvest-app` (Vite + React, JSX, React Query, `services/apiClient.js`).
That repo is **not** in this workspace — paths below come from Appendix B of
`.agents/tasks/frontend-backend-integration-audit/INTEGRATION_AUDIT_REPORT.md`
and must be re-confirmed when the frontend is opened. Nothing here changes this
Go repo except the two small prerequisites in §9.

---

## 1. What is actually missing

| # | Gap | Consequence today |
|---|---|---|
| G1 | No Crypto tab in `AddFundsWidget` | A user has no way to see their deposit address |
| G2 | No QR / copy affordance | Sending test USDC requires typing a 42-char address by hand |
| G3 | No deposit history surface | A sent deposit is invisible; the user cannot tell pending from credited |
| G4 | No polling | Even with G3, status would be frozen at first paint |
| G5 | No disabled-flag handling | With `CRYPTO_ENABLED=false` (the default) the API answers **503**, which would render as a generic error |
| G6 | No admin view | Support cannot see a stuck deposit or trigger a rescan |

The backend already returns everything G1–G4 need, shaped for display:
`kobo_per_usdc`, `required_confirmations`, `explorer_url`, `test_mode`,
`min/max_deposit_usdc`, `notice`. No new endpoints are required for the user
half.

---

## 2. Contract the UI builds against

All under `/api/v1`, bearer auth, standard `{success, data}` envelope.

`GET /wallet/crypto/address` → `data`:

```json
{
  "network": "sepolia", "chain_id": 11155111,
  "address": "0x9f2C…4aE1", "asset": "USDC",
  "token_contract": "0x1c7D4B196Cb0C7B01d743Fbc6116a902379C7238",
  "decimals": 6, "confirmations": 3,
  "min_deposit_usdc": "1", "max_deposit_usdc": "1000",
  "kobo_per_usdc": 100,
  "test_mode": true,
  "notice": "Sepolia testnet — test funds only, no real value."
}
```

`GET /wallet/crypto/deposits?page=1&limit=20` → `data`:

```json
{
  "deposits": [{
    "id": "…", "network": "sepolia", "asset": "USDC", "address": "0x9f2C…4aE1",
    "tx_hash": "0xabc…", "log_index": 12, "block_number": 5123456,
    "usdc_amount": "20", "kobo_credited": 2000,
    "confirmations": 2, "required_confirmations": 3,
    "status": "pending", "reason": "",
    "test_mode": true, "explorer_url": "https://sepolia.etherscan.io/tx/0xabc…",
    "created_at": "…", "updated_at": "…"
  }],
  "total": 1, "page": 1, "page_size": 20
}
```

Two things to handle deliberately:

- **Pagination shape.** This endpoint returns `{deposits,total,page,page_size}`
  inside `data`, not the top-level `pagination` block the rest of the API uses.
  Read `data.deposits` / `data.total`; do not reuse the shared paginator helper.
- **`503` means "feature off", not "broken".** `CRYPTO_ENABLED=false` is the
  default, so most environments will hit this. Treat it as "hide the tab".

Status values: `pending` → `confirmed` → `credited`, or `ignored` (wrong token,
below minimum) / `orphaned` (reorg dropped it). `reason` is non-empty for the
last two.

---

## 3. Work packages

| # | Work | Size | Files (expected) |
|---|---|---|---|
| U1 | `cryptoService.js` — address + deposits calls, `503` mapped to a typed `CRYPTO_DISABLED` error | S | `src/services/cryptoService.js`, `src/services/index.js` |
| U2 | `useCryptoAddress` / `useCryptoDeposits` React Query hooks | S | `src/hooks/useCrypto.js` |
| U3 | `CryptoTab.jsx` — network badge, address + copy, QR, peg line, min/max, testnet notice | M | `src/features/dashboard/CryptoTab.jsx` |
| U4 | Deposit list + status machine + polling + empty/error states | M | `src/features/dashboard/CryptoDepositList.jsx` |
| U5 | Mount as the third tab in `AddFundsWidget`, hidden when `CRYPTO_DISABLED` | S | `src/features/dashboard/AddFundsWidget.jsx` |
| U6 | Admin queue tab: table, status filter, explorer links, Rescan button | M | `src/features/admin/CryptoDepositsTab.jsx`, `AdminDashboard.jsx` |

Sequence: U1 → U2 → U3 → U4 → U5, then U6 independently (U6 depends only on U1's
client + the admin prerequisite in §9).

---

## 4. Screen spec (U3/U4)

**Idle, no deposits**

```
┌ Crypto (test) ─────────────────────────────── Sepolia ⓘ ┐
│  ⚠ Testnet only. Test funds have no value. 1 test USDC = ₦1
│                                                          │
│   Send USDC to                                           │
│   0x9f2C………………………………………………4aE1   [Copy]                  │
│   ┌──────────┐   Network   Sepolia (11155111)            │
│   │   QR     │   Token     USDC (6 dp)                   │
│   └──────────┘   Credits after  3 confirmations          │
│                                                          │
│   Amount: give  [ 200 ]  ₦  →  you send  2.00 USDC       │
│   Min 1 USDC · Max 1000 USDC                             │
│                                                          │
│   No deposits yet.  Get test USDC ↗                      │
└──────────────────────────────────────────────────────────┘
```

- The naira field is **display-only guidance** (`naira / 100` → USDC); it must
  never post an amount. Guard the naive division: use `kobo_per_usdc` from the
  response, never a hardcoded 100.
- `test_mode: true` renders the amber notice **always**, not dismissible. If
  `notice` is non-empty, render it verbatim under the badge.
- Address: monospace, middle-truncated on narrow screens, copy button with a
  1.5 s "Copied" swap; also show the full value in a `title` attribute.
- QR: encode the **plain address** (any wallet's scanner works). Offer a
  secondary "Open in wallet" link using EIP-681 —
  `ethereum:<token_contract>@11155111/transfer?address=<address>&uint256=<base units>`
  — only when an amount has been entered, so the deep link carries the right
  amount. Do not require a wallet connection; these are receive-only addresses.

**Status rows** (one line per deposit, `usdc_amount` → `kobo_credited`):

| status | label | treatment |
|---|---|---|
| `pending` | "Waiting for confirmations — 2 of 3" | spinner, `required_confirmations` from the row |
| `confirmed` | "Confirmed — crediting your wallet" | spinner |
| `credited` | "+₦2,000 credited" | green tick, `explorer_url` link |
| `ignored` | "Not credited — {reason}" | grey, no retry affordance |
| `orphaned` | "Dropped by the network — {reason}" | amber, suggest resend |

`reason` is backend prose; render it as text, never as an error code.

---

## 5. Polling (U4)

React Query, not `setInterval`:

```js
useQuery({
  queryKey: ["crypto", "deposits"],
  queryFn: cryptoService.listDeposits,
  refetchInterval: (q) => {
    const rows = q.state.data?.deposits ?? [];
    const settling = rows.some(d => d.status === "pending" || d.status === "confirmed");
    if (!settling) return false;
    const ageMs = Date.now() - startRef.current;
    return ageMs < 120_000 ? 5_000 : ageMs < 600_000 ? 15_000 : false;
  },
  refetchIntervalInBackground: false,
})
```

Stop after 10 minutes and show a "Check again" button; the worker keeps scanning
regardless, so a manual refresh always converges. Also `invalidateQueries` the
wallet balance on the transition into `credited` so the header total updates
without a reload. `refetchOnWindowFocus: true` so a user returning from MetaMask
sees the new row immediately.

---

## 6. Accessibility and formatting

- Copy button: real `<button>`, `aria-live="polite"` region for "Copied".
- QR: `<img alt="QR code for your USDC deposit address">`; the address text is
  the accessible fallback.
- Status is not colour-only — icon + word.
- Naira: `₦` + thousands separators, 2 dp only when kobo ≠ 0
  (`2000` → `₦2,000`, `2050` → `₦2,050.50`). One shared formatter with the
  wallet, not a fourth local implementation.
- USDC amounts arrive as decimal **strings**; never `parseFloat` them for
  display (precision loss at 6 dp) — render as-is, right-aligned tabular.

---

## 7. Admin tab (U6)

Under the existing Finance area in `AdminDashboard.jsx`, following the tab
pattern already used by Investments/Support:

- Table: created, **user** (name + email), address, amount USDC, kobo credited,
  confirmations `n/3`, status chip, reason, tx (explorer link).
- Filter: status (`pending|confirmed|credited|ignored|orphaned`) + paging.
- Action: **Rescan** → `POST /admin/finance/crypto/rescan`, then invalidate the
  list after ~3 s (the handler schedules the scan asynchronously and answers
  `202`).
- Empty state must say "No deposits" — not an error — since `CRYPTO_ENABLED=false`
  environments return `503` here too; map that to a "Crypto deposits are
  disabled (CRYPTO_ENABLED=false)" explainer rather than a red banner.

---

## 8. Test plan (manual, no new e2e infra)

1. `CRYPTO_ENABLED=false`: tab absent in Add Funds, no console errors, direct
   navigation shows no broken panel.
2. `CRYPTO_ENABLED=true`, signed in: address renders, copy works, QR scans to
   the same address in a phone wallet.
3. Naira → USDC: 200 → 2.00; 50 → 0.50; 0 and negative rejected client-side.
4. Send 1 test USDC from MetaMask → row appears `pending`, count climbs
   `1 of 3` → `2 of 3`, then `credited`, balance rises by ₦100, no reload.
5. Send a non-whitelisted ERC-20 → `ignored` with reason, no balance change.
6. Two accounts: each sees only its own address and rows.
7. Leave the tab open 11 minutes with a `pending` row → polling stops, "Check
   again" appears and works.
8. Admin: deposit visible with the right user, Rescan causes a missed deposit to
   appear within one worker tick (30 s).

That satisfies the C4 acceptance line in the crypto plan ("user sees pending →
credited in the UI").

---

## 9. Backend prerequisites (small, this repo)

**B1 — admin list user identity. ✅ done.** `CryptoDepositResponse` now carries
an optional `user` (`id`, `full_name`, `email`). `CryptoRepository.ListDeposits`
(admin only) does `Preload("User")`; the service projects it only when
`d.User.ID != uuid.Nil`, so `GET /wallet/crypto/deposits` is byte-for-byte
unchanged — the field is absent from user JSON.

**B2 — `explorer_url` on admin rows. ✅ confirmed.** Both lists go through the
same `toResponse`, which builds `https://sepolia.etherscan.io/tx/<tx_hash>`, so
the admin tx column works with no extra change.

Admin row shape now:

```json
{ "id": "…", "tx_hash": "0xabc…", "usdc_amount": "20", "kobo_credited": 2000,
  "status": "credited", "explorer_url": "https://sepolia.etherscan.io/tx/0xabc…",
  "user": { "id": "…", "full_name": "Ada Obi", "email": "ada@example.com" } }
```

Optional, only if U3 wants it: `GET /wallet/crypto/deposits?status=` filter —
not needed with client-side filtering at this volume.

---

## 10. Out of scope

- Mainnet, wallet-connect, or "buy crypto" flows. Test mode is the whole feature;
  the licence question in `DIRECT_PAYMENTS_PLAN.md` §10 still governs whether a
  crediting rail ships at all.
- Push/WebSocket status. Polling is correct here: a 30 s worker tick and 3
  confirmations make sub-second delivery meaningless.
- Real price display. The peg is fixed (`CRYPTO_KOBO_PER_USDC`) and must be
  labelled as a test peg, never as an exchange rate.
- New fonts, colours or design tokens — reuse the existing widget shell.

## 11. Effort

U1+U2 ≈ 0.5 d · U3 ≈ 1 d · U4 ≈ 0.5 d · U5 ≈ 0.2 d · U6 ≈ 1 d · B1/B2 ≈ 0.2 d.
Roughly **3.5 dev-days** end to end, with U1–U5 shippable before U6.
