# Account security primitives

This package contains input validation, password hashing, session-token
creation, and consent-set validation. It is independent of HTTP and database
drivers.

## Invariants

- Mainland China phone numbers are syntax-checked as `^1[3-9][0-9]{9}$`.
  This is an account identifier only; no phone ownership is implied.
- Passwords must be valid UTF-8 and 12-128 bytes. Hash with the pinned
  `golang.org/x/crypto/argon2` implementation using Argon2id. The initial
  embedded-router profile is 32 MiB, two passes and one lane; benchmark and
  review on target hardware before production rollout.
- Encoded password hashes are strictly parsed and resource-bounded before
  verification. Password comparisons use constant-time comparison.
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
