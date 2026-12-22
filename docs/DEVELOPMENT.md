# Development plan

## Repository workflow

- `main`: stable, reviewed milestones only.
- `develop`: integration branch for ongoing work.
- Feature branches: short-lived branches created from `develop`.
- Do not force-push, rewrite history, or modify protected firmware repositories.
- Build against the exact OpenWrt 25.12.7 source/toolchain and RAX3000M device configuration. Do not assume package names or ABI compatibility from another release.

## Milestones and acceptance criteria

### M0 — Repository and build skeleton
- [x] Initialize repository documentation.
- [x] Create an isolated development branch.
- [x] Add initial OpenWrt package skeletons.
- [ ] Cross-compile for the actual RAX3000M target.

### M1 — Service foundation
- [x] Init script, UCI configuration, health/readiness checks.
- [ ] Confirm persistent mount detection and fail-closed behavior on device.
- [ ] Verify clean start/stop/restart and reboot persistence.

### M2 — Accounts and consent
- [x] Mainland phone-format validation; no SMS integration.
- [x] Password input policy and cryptographically random session-token primitives.
- [x] Initial SQLite schema for accounts, sessions, and independent consent records.
- [x] Integrate reviewed Argon2id hashing and verification.
- [x] Integrate SQLite driver and transactional versioned migration runner.
- [x] Implement transactional registration/login persistence, session expiry/revocation, and account disable/delete in the store layer.
- [x] Persist independent consent grants, versions, and revocations.
- [x] Add administrator account listing, password reset, audited superadmin password reveal, and audit-list store operations.
- [x] Add bearer-session login/logout, self-service password change, and server-side administrator authorization for admin endpoints.
- [x] Add consent-aware registration HTTP endpoint; server controls the three consent document versions.
- [x] Add bounded process-local registration/login throttling (registration: 5 per source IP per hour; login: 10 per source IP and 8 per phone per 10 minutes).
- [x] Add account-closure request/review workflow; approval disables login and revokes sessions without deleting account or data.
- [x] Add administrator quota and role changes with audit records; protect the last active superadmin from demotion.
- [x] Cap concurrent Argon2 registration/login operations at two to bound memory pressure on the router.
- [ ] Add HTTPS ingress; keep credentials inaccessible until trusted HTTPS termination is verified.
- [ ] Test concurrent registration and session invalidation.

### M3 — Browser cloud drive
- [x] Per-user UUID directories and session-derived account authorization.
- [x] Streaming single-file upload with size limits and atomic quota reservation.
- [x] List, download, and delete file API with server-side quota accounting.
- [ ] Browser multi-file upload UI with progress.
- [ ] Rename, folder creation, image preview, and video streaming.
- [ ] Run concurrent upload, disk-full, read-only, unplug, and traversal tests on the target.

### M4 — openNDS integration
- [ ] Verify installed openNDS version and FAS protocol on the target firmware.
- [ ] Implement portal adapter and authorization/deauthorization.
- [ ] Verify unauthenticated isolation and session expiry behavior.

### M5 — LuCI administration
- [x] Initial read-only service status page and restricted rpcd ACL.
- [x] Restrict backend admin API routes to authenticated administrators; password reveal and role changes are superadmin-only.
- [x] Specify the fixed-route administrator RPC bridge trust model and HTTPS gate.
- [x] Implement the Go rpcd helper's fixed-route method allowlist for login/logout, forced self-service password change, account listing, quota, password reset/reveal, closure review, audit, and role changes; keep it out of the LuCI ACL.
- [ ] Run bridge and backend Go tests; cross-compile with the pinned RAX3000M toolchain; verify rpcd discovery, ACL isolation, and HTTPS enforcement before exposing it.
- [ ] Build user management, quota, closure review, and audit views.
- [ ] Add storage health, Wi-Fi policy, and consent-version management views.

### M6 — Release
- [ ] Reproducible IPK build for RAX3000M.
- [ ] Upgrade/rollback and data migration tests.
- [ ] Security review and documented installation/uninstallation.

## Required hardware validation

Before claiming compatibility, test on the actual RAX3000M image: CPU architecture, available RAM/flash, USB disk filesystem, mount path, openNDS version/configuration, firewall zones, HTTPS certificate strategy, and concurrent upload performance.
