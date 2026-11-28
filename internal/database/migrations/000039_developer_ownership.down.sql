-- Rollback for 000039.
--
-- REFUSED while there is anything to lose. The old CHECK constraints cannot
-- represent the review lane, so rolling back would have to rewrite a property's
-- lifecycle status or its audit trail. Silently rewriting either is worse than a
-- failed migration: a listing that passed review must not become "draft" because
-- someone rolled the schema back.

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM properties
        WHERE status IN ('submitted', 'in_review', 'changes_requested', 'approved', 'rejected')
    ) THEN
        RAISE EXCEPTION
            'cannot roll back 000039: properties exist in a review status; resolve them first';
    END IF;

    IF EXISTS (
        SELECT 1 FROM properties WHERE developer_id IS NOT NULL
    ) THEN
        RAISE EXCEPTION
            'cannot roll back 000039: listings are owned by a developer; unassign them first';
    END IF;

    IF EXISTS (
        SELECT 1 FROM property_status_history
        WHERE to_status IN ('submitted', 'in_review', 'changes_requested', 'approved', 'rejected')
           OR from_status IN ('submitted', 'in_review', 'changes_requested', 'approved', 'rejected')
    ) THEN
        RAISE EXCEPTION
            'cannot roll back 000039: the status history records a review transition';
    END IF;

    IF EXISTS (SELECT 1 FROM developers) THEN
        RAISE EXCEPTION
            'cannot roll back 000039: developer records exist; verification evidence would be lost';
    END IF;
END $$;

-- Restore the pre-000039 status vocabulary.
ALTER TABLE property_status_history DROP CONSTRAINT IF EXISTS chk_property_status_history_to;
ALTER TABLE property_status_history ADD CONSTRAINT chk_property_status_history_to
    CHECK (to_status IN ('draft', 'active', 'funded', 'completed'));

ALTER TABLE property_status_history DROP CONSTRAINT IF EXISTS chk_property_status_history_from;
ALTER TABLE property_status_history ADD CONSTRAINT chk_property_status_history_from
    CHECK (
        from_status IS NULL
        OR from_status IN ('draft', 'active', 'funded', 'completed')
    );

ALTER TABLE properties DROP CONSTRAINT IF EXISTS chk_properties_status;
ALTER TABLE properties ADD CONSTRAINT chk_properties_status
    CHECK (status IN ('draft', 'active', 'funded', 'completed'));

-- Drop ownership.
DROP INDEX IF EXISTS idx_properties_developer;
ALTER TABLE properties DROP COLUMN IF EXISTS developer_id;

DROP TABLE IF EXISTS developers;
