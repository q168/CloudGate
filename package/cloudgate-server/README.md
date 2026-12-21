# cloudgate-server

Go backend package for CloudGate.

Implemented in the current development branch:
- Loopback-only HTTP service, health/readiness checks, and fail-closed persistent-mount validation.
- SQLite database initialization and transactional migrations.
- Mainland mobile-number validation, Argon2id login hashes, random sessions and UUIDs.
- Bearer-session login/logout and self-service password-change endpoints.
- Administrator account listing, password reset, session revocation, audit listing, and superadmin-only password viewing.
- Password-view copies are AES-256-GCM encrypted; the key is stored at `/etc/cloudgate/password.key` with restrictive permissions, outside the user-data mount.
- One-time superadmin bootstrap using `-bootstrap-admin-phone`; the generated temporary password is printed once and must be changed after first login.

The listener defaults to `127.0.0.1:9080`. The current service has consent-aware registration, bounded process-local login/registration throttling, but no HTTPS ingress, file API, openNDS FAS adapter, or LuCI screens. Do not expose it to guest networks or use credential endpoints without a trusted HTTPS layer.

The Go tests have been authored but have not yet been run in the current environment because dependency downloads were unavailable. No target IPK or RAX3000M hardware validation is claimed.

- Account closure is approval-gated: user requests are marked pending only; administrator approval disables the account and revokes sessions without deleting the account or user data. Rejections are recorded and leave the account active.


## Registration API

`POST /auth/register` accepts a mainland China mobile number, password, and three separate consent booleans (`wifi_terms`, `storage_terms`, `privacy_notice`). All three must be true. The server assigns the consent document version (`1`) and persists each grant independently; clients cannot submit or override the version. Registration does not verify phone ownership and does not send SMS. Registration is limited to 5 attempts per source IP per hour. Login is limited to 10 attempts per source IP and 8 attempts per phone per 10 minutes. Limits are process-local and reset on restart; keep the service loopback-only until trusted HTTPS ingress and deployment-specific proxy handling are implemented.


## Registration and request throttling

`POST /auth/register` accepts a phone number, password, and three separately versioned consent grants (`wifi_terms`, `storage_terms`, `privacy_notice`). It does not send SMS and does not prove phone ownership. Registration is limited to 5 requests per client IP per hour; login is limited to 10 requests per client IP and 8 attempts per phone per 10 minutes. Limits are bounded, process-local fixed windows. The server trusts only the socket `RemoteAddr`; it ignores forwarded headers because no trusted reverse proxy is configured. HTTPS ingress and guest-network isolation remain prerequisites before exposing credentials beyond loopback.
