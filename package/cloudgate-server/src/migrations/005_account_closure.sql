-- Account closure is an approval workflow. Never cascade-delete user data.
CREATE TABLE IF NOT EXISTS account_closure_requests (
    id TEXT PRIMARY KEY,
    account_id TEXT NOT NULL REFERENCES accounts(id),
    status TEXT NOT NULL CHECK (status IN ('pending','approved','rejected')),
    requested_at INTEGER NOT NULL,
    reviewed_at INTEGER,
    reviewed_by TEXT REFERENCES accounts(id),
    UNIQUE(id, account_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS idx_one_pending_closure_per_account
    ON account_closure_requests(account_id) WHERE status = 'pending';
CREATE INDEX IF NOT EXISTS idx_closure_status_requested
    ON account_closure_requests(status, requested_at);
