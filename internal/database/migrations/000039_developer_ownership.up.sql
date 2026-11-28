-- Migration 000039: developer ownership + property review lifecycle
--
-- Two changes the developer portal depends on.
--
-- 1. A `developers` row is a property company: who it is, whether PropVest has
--    verified it, and which account owns it. `properties.developer_id` is
--    NULLABLE on purpose — every listing that exists today was created by an
--    admin and is platform-owned. A migration must not invent an owner;
--    assigning one is an audited admin action.
--
-- 2. The property lifecycle gains a review lane:
--
--        draft → submitted → in_review → approved | changes_requested | rejected
--        approved → active
--
--    `draft → active` is kept so the existing admin "publish" path still works
--    for platform-owned listings. The developer API (Phase 2) exposes only the
--    reviewed path, so a partner cannot publish around the queue.
--
-- The status lists here and in internal/models/property_lifecycle.go must stay
-- identical; a unit test reads this file and fails if they drift.

-- ═══════════════════════════════════════════════════════════════════════════
-- DEVELOPERS (property partners)
-- ═══════════════════════════════════════════════════════════════════════════

CREATE TABLE IF NOT EXISTS developers (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),

    -- The account that signs in to the developer portal. One organisation per
    -- account for now: real team membership needs its own table, and sharing a
    -- login is how the wrong company ends up owning a listing.
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,

    organization_name VARCHAR(200) NOT NULL,
    registration_number VARCHAR(80),
    contact_email VARCHAR(255) NOT NULL,
    contact_phone VARCHAR(32),
    country VARCHAR(100) NOT NULL DEFAULT 'Nigeria',

    -- pending | verified | suspended | rejected
    verification_status VARCHAR(20) NOT NULL DEFAULT 'pending',
    verified_at TIMESTAMP NULL,
    -- SET NULL, not NO ACTION: an admin account being deleted must not be
    -- blocked by the fact that it once verified a developer.
    verified_by UUID REFERENCES users(id) ON DELETE SET NULL,
    notes TEXT,

    created_at TIMESTAMP NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP NOT NULL DEFAULT NOW(),

    CONSTRAINT uq_developers_user UNIQUE (user_id),

    CONSTRAINT chk_developers_verification_status
        CHECK (verification_status IN ('pending', 'verified', 'suspended', 'rejected'))
);

CREATE INDEX IF NOT EXISTS idx_developers_verification_status
    ON developers(verification_status);

COMMENT ON TABLE developers IS
    'Property companies (developers) that list on PropVest. '
    'verification_status gates whether the account may submit listings.';

COMMENT ON COLUMN developers.verification_status IS
    'pending (awaiting review), verified (may submit listings), '
    'suspended (temporarily blocked), rejected (refused).';

-- ═══════════════════════════════════════════════════════════════════════════
-- PROPERTY OWNERSHIP
-- ═══════════════════════════════════════════════════════════════════════════

-- NULL = platform-owned. ON DELETE SET NULL so removing a developer record
-- never deletes a listing (and never orphan-deletes its investments).
ALTER TABLE properties
    ADD COLUMN IF NOT EXISTS developer_id UUID REFERENCES developers(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS idx_properties_developer
    ON properties(developer_id)
    WHERE deleted_at IS NULL AND developer_id IS NOT NULL;

COMMENT ON COLUMN properties.developer_id IS
    'Owning property company. NULL means platform-owned (created by an admin '
    'before developer ownership existed). Assignment is an audited admin action.';

-- ═══════════════════════════════════════════════════════════════════════════
-- LIFECYCLE: widen the status constraints to the review lane
-- ═══════════════════════════════════════════════════════════════════════════

ALTER TABLE properties DROP CONSTRAINT IF EXISTS chk_properties_status;
ALTER TABLE properties ADD CONSTRAINT chk_properties_status
    CHECK (status IN (
        'draft', 'submitted', 'in_review', 'changes_requested', 'approved', 'rejected',
        'active', 'funded', 'completed'
    ));

COMMENT ON COLUMN properties.status IS
    'Review lane: draft, submitted, in_review, changes_requested, approved, rejected. '
    'Market lane: active, funded, completed. Only market-lane listings are public. '
    'Allowed moves live in internal/models/property_lifecycle.go.';

ALTER TABLE property_status_history DROP CONSTRAINT IF EXISTS chk_property_status_history_from;
ALTER TABLE property_status_history ADD CONSTRAINT chk_property_status_history_from
    CHECK (
        from_status IS NULL
        OR from_status IN (
            'draft', 'submitted', 'in_review', 'changes_requested', 'approved', 'rejected',
            'active', 'funded', 'completed'
        )
    );

ALTER TABLE property_status_history DROP CONSTRAINT IF EXISTS chk_property_status_history_to;
ALTER TABLE property_status_history ADD CONSTRAINT chk_property_status_history_to
    CHECK (
        to_status IN (
            'draft', 'submitted', 'in_review', 'changes_requested', 'approved', 'rejected',
            'active', 'funded', 'completed'
        )
    );
