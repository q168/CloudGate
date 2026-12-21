-- Ensure that a user has at most one active grant for each independent
-- consent type. Revoked historical records remain available for audit.
CREATE UNIQUE INDEX IF NOT EXISTS idx_consent_one_active_grant
    ON consent_records(account_id, consent_kind)
    WHERE revoked_at IS NULL;
