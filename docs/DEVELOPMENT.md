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
- [x] Cap concurrent Argon2 registration/login operations at two to bound memory pressure on the router.
- [ ] Add HTTPS ingress; keep credentials inaccessible until trusted HTTPS termination is verified.
- [ ] Test concurrent registration and session invalidation.

### M3 — Browser cloud drive
- [ ] Per-user UUID directories and strict authorization.
- [ ] Streaming multi-file upload with progress and server-side quotas.
- [ ] List, download, rename, folder creation, delete, image preview, video streaming.
- [ ] Concurrent upload, disk-full, read-only, unplug, and traversal tests.

### M4 — openNDS integration
- [ ] Verify installed openNDS version and FAS protocol on the target firmware.
- [ ] Implement portal adapter and authorization/deauthorization.
- [ ] Verify unauthenticated isolation and session expiry behavior.

### M5 — LuCI administration
- [ ] Service status, storage health, user management, quota settings.
- [ ] Wi-Fi policy, consent versioning, and audit log.
- [x] Restrict current admin API routes to authenticated administrators; password reveal is superadmin-only.
- [ ] Build the LuCI views and ACLs.

### M6 — Release
- [ ] Reproducible IPK build for RAX3000M.
- [ ] Upgrade/rollback and data migration tests.
- [ ] Security review and documented installation/uninstallation.

## Required hardware validation

Before claiming compatibility, test on the actual RAX3000M image: CPU architecture, available RAM/flash, USB disk filesystem, mount path, openNDS version/configuration, firewall zones, HTTPS certificate strategy, and concurrent upload performance.
