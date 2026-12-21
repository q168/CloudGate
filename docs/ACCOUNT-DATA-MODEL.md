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

## Password hashing

The server pins `golang.org/x/crypto v0.41.0` (BSD-3-Clause), whose module
declares Go 1.23.0 compatibility. Passwords are hashed with Argon2id using a
32 MiB memory cost, two passes, one lane, a random 16-byte salt and a 32-byte
derived key. The encoded parameters are bounded before verification to avoid
database corruption turning into an unbounded memory/CPU request. The profile
must be benchmarked on the target router before production enablement.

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
opaque UUID generation, consent validation, the initial SQLite schema and a
transactional migration runner are present. The migration runner accepts a
`database/sql` handle, but no SQLite driver is selected or registered yet.
Account registration/login, session persistence and HTTP middleware are not
implemented yet. The server must remain loopback-only until HTTPS ingress and
guest-network isolation are complete.
