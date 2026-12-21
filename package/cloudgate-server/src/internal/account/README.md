# Account security primitives

This package contains deterministic input validation, random session-token
creation, token hashing, and consent-set validation. It is intentionally
independent of HTTP and database drivers.

## Invariants

- Mainland China phone numbers are syntax-checked as `^1[3-9][0-9]{9}$`.
  This is an account identifier only; no phone ownership is implied.
- Passwords must be valid UTF-8 and 12-128 bytes. The caller must hash them
  with a reviewed Argon2id implementation; this package does not invent a
  password hash.
- Session tokens contain 256 bits from `crypto/rand`. Persist only the
  SHA-256 digest returned by `SessionTokenHash`; SHA-256 here is not a
  password hashing algorithm.
- Wi-Fi terms, storage terms, and privacy notice are three separate consent
  records. Each persisted record must include the exact document version and
  grant timestamp. A later revocation is a separate timestamp, not deletion.
- A quota of zero means storage is not provisioned; storage writes must fail
  closed until an administrator assigns a positive quota.

The schema in `migrations/001_accounts.sql` defines the initial SQLite data
model. It is not yet wired to a runtime database driver or migration runner.
