-- Reverse of 000038.
--
-- G U A R D   F I R S T.  A rollback deletes the only copy of every
-- subscription's payment schedule: offplan_instalments is dropped and
-- terms_snapshot (which also carries the schedule) goes with it. Subscriptions
-- themselves survive, so the rollback would leave active contracts with no due
-- dates and no amounts — the exact state P1 fixed, and a state the customer has
-- already been shown a schedule for.
--
-- So: if any schedule rows exist this file aborts before touching anything.
-- Nothing is dropped, nothing is rebuilt, and the operator has to decide
-- explicitly (back up / export / cancel the subscriptions) before rolling back.
-- A migration that loses contract terms must fail loudly, not succeed quietly.

DO $$
DECLARE
    row_count       BIGINT;
    scheduled_subs  BIGINT;
BEGIN
    SELECT COUNT(*), COUNT(DISTINCT subscription_id)
      INTO row_count, scheduled_subs
      FROM offplan_instalments;

    IF row_count > 0 THEN
        RAISE EXCEPTION
            'Refusing to roll back 000038: % instalment rows across % subscriptions would be dropped, leaving those subscriptions without a payment schedule.',
            row_count, scheduled_subs
            USING DETAIL = 'offplan_instalments and offplan_subscriptions.terms_snapshot are the only stored copies of the disclosed schedule.',
                  HINT = 'Export or cancel the affected subscriptions (or restore from a backup) before rolling back. To discard the data deliberately, TRUNCATE offplan_instalments and re-run the rollback.';
    END IF;
END $$;

-- offplan_projects.plans comes back first (rebuilt from offplan_plans, which is
-- the only surviving copy of the plan data after the up migration), then the
-- schedule rows, the snapshot columns and finally the plans table.

ALTER TABLE offplan_projects ADD COLUMN IF NOT EXISTS plans JSONB NOT NULL DEFAULT '[]';

UPDATE offplan_projects p
SET plans = COALESCE((
    SELECT jsonb_agg(jsonb_build_object(
               'id', pl.plan_id,
               'label', pl.label,
               'months', pl.months,
               'rate', pl.rate_pct
           ) ORDER BY pl.months)
    FROM offplan_plans pl
    WHERE pl.project_id = p.id
), '[]'::jsonb);

DROP TABLE IF EXISTS offplan_instalments;

ALTER TABLE offplan_subscriptions
    DROP CONSTRAINT IF EXISTS chk_offplan_subs_terms_version;
ALTER TABLE offplan_subscriptions
    DROP COLUMN IF EXISTS terms_snapshot,
    DROP COLUMN IF EXISTS terms_version;

DROP TABLE IF EXISTS offplan_plans;
