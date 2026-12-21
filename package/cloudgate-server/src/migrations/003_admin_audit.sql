-- CloudGate migration 003: administrator roles and append-only security audit.
ALTER TABLE accounts ADD COLUMN force_password_change INTEGER NOT NULL DEFAULT 0 CHECK (force_password_change IN (0, 1));
CREATE TABLE IF NOT EXISTS account_roles (
    account_id TEXT PRIMARY KEY REFERENCES accounts(id) ON DELETE CASCADE,
    role       TEXT NOT NULL CHECK (role IN ('admin', 'superadmin')),
    granted_at INTEGER NOT NULL,
    granted_by TEXT REFERENCES accounts(id)
);

CREATE TABLE IF NOT EXISTS security_audit (
    id          TEXT PRIMARY KEY,
    actor_id    TEXT REFERENCES accounts(id),
    subject_id  TEXT REFERENCES accounts(id),
    action      TEXT NOT NULL,
    details     TEXT NOT NULL DEFAULT '{}',
    created_at  INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_security_audit_created ON security_audit(created_at);
CREATE INDEX IF NOT EXISTS idx_security_audit_subject ON security_audit(subject_id, created_at);
