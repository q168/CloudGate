# cloudgate-server

Go backend package for CloudGate.

Implemented in the current development branch:
- Loopback-only HTTP service, health/readiness checks, and fail-closed persistent-mount validation.
- SQLite database initialization and transactional migrations.
- Mainland mobile-number validation, Argon2id login hashes, random sessions and UUIDs.
- Bearer-session login/logout and self-service password-change endpoints.
- Administrator account listing, password reset, session revocation, role management by superadmins, audit listing, and superadmin-only password viewing.
- Password-view copies are AES-256-GCM encrypted; the key is stored at `/etc/cloudgate/password.key` with restrictive permissions, outside the user-data mount.
- One-time superadmin bootstrap using `-bootstrap-admin-phone`; the generated temporary password is printed once and must be changed after first login.
- Atomic storage quota reservation/release primitives. A zero quota disables storage; concurrent reservations cannot exceed the configured positive quota. Startup recovery removes abandoned `.upload-*` regular staging files from valid private UUID directories, then measures every remaining regular file and reconciles each account's `used_bytes` before HTTP routes are enabled. Missing account directories measure as zero; unreadable directories fail startup rather than silently undercounting. This does not delete user files or orphaned directories.
- Per-account filesystem primitives under UUID-named directories, with strict account-ID/name validation, private directory/file permissions, no-follow file opens, no-overwrite creation, and regular-file-only deletion.
- Authenticated `GET /files`, `PUT /files/{name}`, `GET /files/{name}`, and `DELETE /files/{name}` endpoints. The file-list response also includes the account quota and current usage. Uploads are staged before publication, capped at 32 MiB, reject empty bodies, reserve the exact byte count against the account quota, and roll back reservations if publication fails. Deletion releases the recorded file size from quota; a failed quota reconciliation conservatively leaves usage charged. File identity is derived exclusively from the bearer session, and every file operation requires an active storage-consent grant.

The package also builds the `cloudgate-admin` Go executable, installed as the `cloudgate_admin` rpcd exec-plugin helper installed under `/usr/libexec/rpcd/`. Its fixed-route allowlist covers login/logout, authenticated current-admin identity, forced self-service password change, account listing, quota changes, password reset, closure listing/review, audit listing, role changes, and superadmin password reveal; the helper is not yet granted a LuCI ACL, so it is not browser-accessible. Its bridge tests have been authored but not run.

The listener defaults to `127.0.0.1:9080`. The current service has consent-aware registration, bounded process-local login/registration throttling and a two-slot Argon2 concurrency cap, but no HTTPS ingress or openNDS FAS adapter. A gated LuCI administrator view is present in source, including account/quota/password operations, closure review, audit browsing, and superadmin-only role/password-reveal controls. It remains hidden behind an ACL group that has not been granted; the status view retains its separate read-only ACL. File upload/download remains loopback-only and must not be exposed directly to guest networks. Do not expose it to guest networks or use credential endpoints without a trusted HTTPS layer.

The storage package tests cover account isolation, traversal/name rejection, symlink rejection, no-overwrite creation, upload size limits, empty-file rejection, exact quota reservation callbacks, and rollback on publication failure, safe abandoned-staging cleanup, and complete regular-file usage measurement. Store tests cover exact usage reconciliation. HTTP integration tests cover authenticated upload/list/download/delete, cross-account denial, revoked storage consent, quota exhaustion, and empty/oversized uploads. The Go tests have been authored but have not yet been run in the current environment because dependency downloads were unavailable. No target IPK or RAX3000M hardware validation is claimed.

- Account closure is approval-gated: user requests are marked pending only; administrator approval disables the account and revokes sessions without deleting the account or user data. Rejections are recorded and leave the account active.

Administrator quota management: `PUT /admin/accounts/{id}/quota` accepts `{"quota_bytes": 1073741824}` and requires an active admin or superadmin session. Quota changes and `account.quota_changed` audit records are committed in one database transaction. A quota of zero disables further storage; reducing quota below current usage does not delete existing files, but prevents additional uploads until usage is below the new limit.

## Registration API

`POST /auth/register` accepts a mainland China mobile number, password, and three separate consent booleans (`wifi_terms`, `storage_terms`, `privacy_notice`). All three must be true. The server assigns the consent document version (`1`) and persists each grant independently; clients cannot submit or override the version. Registration does not verify phone ownership and does not send SMS. Registration is limited to 5 attempts per source IP per hour. Login is limited to 10 attempts per source IP and 8 attempts per phone per 10 minutes. Limits are process-local and reset on restart; forwarded headers are ignored. Registration and login share a two-slot Argon2 semaphore to cap concurrent memory-hard operations on the router. Keep the service loopback-only until trusted HTTPS ingress and deployment-specific proxy handling are implemented.


Administrator role management: `PUT /admin/accounts/{id}/role` accepts `{"role":"admin"}` or `{"role":"superadmin"}`. The caller must have an active superadmin role; ordinary admins receive 403. Role changes and `account.role_changed` audit records are committed together. Invalid roles are rejected with 400. Initial superadmin provisioning remains an offline bootstrap operation. The service refuses to demote the final active superadmin (HTTP 409), preventing accidental loss of the superadmin control plane; demotion is allowed once another active superadmin exists.
