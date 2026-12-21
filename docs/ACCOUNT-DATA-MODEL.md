# Account data model — milestone A1

This milestone establishes the persistence contract before selecting and
integrating the SQLite driver and Argon2id implementation.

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

## Deliberately not implemented in A1

The schema is not yet connected to a database driver, and there is no account
HTTP endpoint, Argon2id verifier, session middleware, administrator UI, or
openNDS FAS integration in this milestone. Those features must be implemented
and tested before enabling the service beyond its loopback diagnostic mode.
