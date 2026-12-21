-- CloudGate account schema, migration 001.
-- Apply only after confirming the persistent data mount is present and writable.
PRAGMA foreign_keys = ON;

CREATE TABLE IF NOT EXISTS schema_migrations (
    version       INTEGER PRIMARY KEY,
    applied_at    INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS accounts (
    id              TEXT PRIMARY KEY, -- immutable UUID; also the storage directory key
    phone           TEXT NOT NULL UNIQUE,
    password_hash   TEXT NOT NULL, -- Argon2id encoded hash; never plaintext
    status          TEXT NOT NULL DEFAULT 'active'
                    CHECK (status IN ('active', 'disabled', 'deleted')),
    quota_bytes     INTEGER NOT NULL DEFAULT 0 CHECK (quota_bytes >= 0),
    used_bytes      INTEGER NOT NULL DEFAULT 0 CHECK (used_bytes >= 0),
    created_at      INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_accounts_status ON accounts(status);

CREATE TABLE IF NOT EXISTS sessions (
    token_hash      BLOB PRIMARY KEY, -- SHA-256 of a random 256-bit token
    account_id      TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    created_at      INTEGER NOT NULL,
    expires_at      INTEGER NOT NULL,
    revoked_at      INTEGER,
    CHECK (expires_at > created_at)
);

CREATE INDEX IF NOT EXISTS idx_sessions_account ON sessions(account_id);
CREATE INDEX IF NOT EXISTS idx_sessions_expiry ON sessions(expires_at);

CREATE TABLE IF NOT EXISTS consent_records (
    id               TEXT PRIMARY KEY,
    account_id       TEXT NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
    consent_kind     TEXT NOT NULL
                     CHECK (consent_kind IN ('wifi_terms', 'storage_terms', 'privacy_notice')),
    document_version TEXT NOT NULL,
    granted_at       INTEGER NOT NULL,
    revoked_at       INTEGER
);

CREATE INDEX IF NOT EXISTS idx_consents_account_kind
    ON consent_records(account_id, consent_kind, granted_at);

INSERT OR IGNORE INTO schema_migrations(version, applied_at)
VALUES (1, CAST(strftime('%s', 'now') AS INTEGER));
