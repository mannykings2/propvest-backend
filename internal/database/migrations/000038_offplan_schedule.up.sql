-- ── Off-plan instalment schedule and terms snapshot (P1) ───────────────────
--
-- P1 of docs/OFFPLAN_LIFECYCLE_PLAN.md: no money moves here. This migration
-- gives a subscription a real payment schedule and freezes the terms the
-- customer agreed to, so a later pricing change cannot reach back into an
-- existing contract.
--
-- Three things:
--   1. offplan_plans becomes the ONE home for instalment plans. It replaces the
--      `plans` JSONB on offplan_projects (dropped at the end of this file),
--      which stored the same months/rate twice and could not be scheduled
--      ("months" cannot be selected out of a label like "12m").
--   2. offplan_instalments — one row per due date. UNIQUE (subscription_id, seq)
--      is the idempotency guarantee the P2/P3 collection path relies on.
--   3. offplan_subscriptions.terms_version / terms_snapshot — what was disclosed
--      at signature (price, down payment, fee rule, schedule).
--
-- The down-payment percentage is NOT here: it is the project's requirement
-- (offplan_projects.down_pct), the number the customer is shown, and the basis
-- of the fee. Keeping a per-plan copy would let the two disagree.
--
-- Cancellation columns (cancelled_at, refunded_kobo, cancellation_fee_kobo) are
-- deliberately absent: they belong with the cancellation endpoint in P4.

-- ═════════════════════════════════════════════════════════════════════════
-- 1. offplan_plans — the only plan store
-- ═════════════════════════════════════════════════════════════════════════
CREATE TABLE IF NOT EXISTS offplan_plans (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    project_id  UUID NOT NULL REFERENCES offplan_projects(id) ON DELETE CASCADE,
    plan_id     VARCHAR(20) NOT NULL,
    -- label is what the UI shows ("12 Months"); plan_id is the key the API
    -- accepts in a subscribe request ("12m").
    label       VARCHAR(60) NOT NULL,
    months      INT NOT NULL,
    grace_days  INT NOT NULL DEFAULT 0,
    -- rate_pct is the rate the nested `plans` JSONB used to carry. Nothing
    -- charges or displays it: the only reader left is down.sql, which rebuilds
    -- that JSONB from this column. Dropping it would make the rollback lossy.
    rate_pct    NUMERIC(6,2) NOT NULL DEFAULT 0,
    is_active   BOOLEAN NOT NULL DEFAULT TRUE,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_offplan_plans_months CHECK (months > 0),
    CONSTRAINT chk_offplan_plans_grace CHECK (grace_days >= 0),
    CONSTRAINT chk_offplan_plans_rate CHECK (rate_pct >= 0),
    CONSTRAINT uq_offplan_plans_project_plan UNIQUE (project_id, plan_id)
);

CREATE INDEX IF NOT EXISTS idx_offplan_plans_project
    ON offplan_plans(project_id) WHERE is_active;

COMMENT ON TABLE offplan_plans IS
    'Instalment plans, the single source for scheduling and for the plans array '
    'the UI renders. offplan_projects.down_pct remains the project requirement.';

-- Copy the plans out of the JSONB the seed migration wrote, then drop it.
INSERT INTO offplan_plans (project_id, plan_id, label, months, grace_days, rate_pct)
SELECT p.id,
       pl->>'id',
       COALESCE(NULLIF(pl->>'label', ''), (pl->>'months')::INT || ' Months'),
       (pl->>'months')::INT,
       0,
       COALESCE((pl->>'rate')::NUMERIC, 0)
FROM offplan_projects p
CROSS JOIN LATERAL jsonb_array_elements(p.plans) pl
WHERE pl->>'id' IS NOT NULL
  AND pl->>'months' IS NOT NULL
  AND (pl->>'months')::INT > 0
ON CONFLICT (project_id, plan_id) DO NOTHING;

ALTER TABLE offplan_projects DROP COLUMN IF EXISTS plans;

-- ═════════════════════════════════════════════════════════════════════════
-- 2. offplan_instalments
-- ═════════════════════════════════════════════════════════════════════════
CREATE TABLE IF NOT EXISTS offplan_instalments (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    subscription_id  UUID NOT NULL REFERENCES offplan_subscriptions(id) ON DELETE CASCADE,
    seq              INT NOT NULL,
    due_date         DATE NOT NULL,
    amount_due_kobo  BIGINT NOT NULL,
    amount_paid_kobo BIGINT NOT NULL DEFAULT 0,
    late_fee_kobo     BIGINT NOT NULL DEFAULT 0,
    status           VARCHAR(20) NOT NULL DEFAULT 'pending'
                     CHECK (status IN ('pending','paid','partial','waived','cancelled')),
    paid_at          TIMESTAMPTZ,
    wallet_txn_id    UUID REFERENCES wallet_transactions(id),
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_offplan_instalments_seq CHECK (seq > 0),
    CONSTRAINT chk_offplan_instalments_due CHECK (amount_due_kobo > 0),
    CONSTRAINT chk_offplan_instalments_paid CHECK (amount_paid_kobo >= 0),
    CONSTRAINT chk_offplan_instalments_late CHECK (late_fee_kobo >= 0),
    -- The scheduler's idempotency key: a due instalment can never be inserted
    -- twice, so a retried job cannot double-debit a wallet.
    CONSTRAINT uq_offplan_instalments_sub_seq UNIQUE (subscription_id, seq)
);

-- The scheduler scans "what is due and unpaid"; keep that index narrow.
CREATE INDEX IF NOT EXISTS idx_offplan_instalments_due
    ON offplan_instalments(due_date, status) WHERE status IN ('pending','partial');
CREATE INDEX IF NOT EXISTS idx_offplan_instalments_sub
    ON offplan_instalments(subscription_id, seq);

COMMENT ON TABLE offplan_instalments IS
    'Instalment schedule. amount_paid_kobo stays 0 until P2 adds the collection '
    'endpoint; no money moves in P1.';

-- ═════════════════════════════════════════════════════════════════════════
-- 3. Terms snapshot on the subscription
-- ═════════════════════════════════════════════════════════════════════════
ALTER TABLE offplan_subscriptions
    ADD COLUMN IF NOT EXISTS terms_version  INT NOT NULL DEFAULT 1,
    ADD COLUMN IF NOT EXISTS terms_snapshot JSONB;

ALTER TABLE offplan_subscriptions
    DROP CONSTRAINT IF EXISTS chk_offplan_subs_terms_version;
ALTER TABLE offplan_subscriptions
    ADD CONSTRAINT chk_offplan_subs_terms_version CHECK (terms_version > 0);

COMMENT ON COLUMN offplan_subscriptions.terms_snapshot IS
    'Disclosed terms at signature: unit price, down payment, fee rule and rate as '
    'applied, balance, plan and the full schedule. Written once at subscribe.';
