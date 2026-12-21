# Account data model — milestone A1

## Tables

- `accounts`: immutable UUID, unique canonical phone identifier, encoded
  Argon2id hash, administrative status, quota and usage counters.
- `sessions`: SHA-256 digest of a random 256-bit bearer token, account
  reference, expiry and revocation timestamps. Raw bearer tokens are never
  stored.
- `consent_records`: separate append-oriented grants for Wi-Fi terms,
  storage terms and privacy notice, with exact document version and
  timestamps. Revocation is recorded explicitly.
- `schema_migrations`: applied migration versions.

A partial unique index permits only one active grant per account and consent
kind. Revoked records remain in the table for audit history; re-consent creates
a new versioned record rather than overwriting the prior grant.

## Password hashing

The server pins `golang.org/x/crypto v0.41.0` (BSD-3-Clause), whose module
declares Go 1.23.0 compatibility. Passwords are hashed with Argon2id using a
32 MiB memory cost, two passes, one lane, a random 16-byte salt and a 32-byte
derived key. The encoded parameters are bounded before verification to avoid
database corruption turning into an unbounded memory/CPU request. The profile
must be benchmarked on the target router before production enablement.\n\nSQLite is provided by `github.com/mattn/go-sqlite3 v1.14.24` (MIT), using its
bundled SQLite amalgamation and CGO. The database file is created with mode
0600 below an existing private (0700 or stricter), non-symlink parent directory.
The opener deliberately does not create missing parent directories; startup
must validate the persistent mount before calling it.

## Fail-closed rules

- A zero quota means no storage has been provisioned. It is not unlimited.
- Disabled/deleted accounts cannot authenticate or use storage.
- Expired or revoked sessions cannot authenticate.
- A missing or read-only persistent mount must block account writes and all
  storage writes; never fall back to overlay or temporary storage.
- A phone number is not an authentication factor. Registration and login
  always require a password.
- Consent to Wi-Fi access does not imply consent to cloud storage or privacy
  terms.

## Implementation status

Phone validation, password policy, Argon2id hash/verify, random session tokens,
opaque UUID generation, consent validation, the initial SQLite schema,
transactional migration runner, SQLite driver/open helper, and transactional
account registration/login/session/account-status store operations are present.
Account HTTP endpoints, request throttling, session middleware, consent
revocation endpoints, and administrator authorization are not implemented yet. The server must remain loopback-only until HTTPS ingress and
guest-network isolation are complete.


## Account closure

A user closure request creates a pending row in `account_closure_requests`; it
does not change account status, revoke sessions, or delete any content.
Only an active administrator can approve or reject it. Approval changes the
account status to `disabled` and revokes its sessions while retaining the
account, files, consent history, and audit records. Rejection leaves the
account active. No physical deletion is performed by this workflow.
