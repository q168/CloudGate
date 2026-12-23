# Security requirements

These are release-blocking requirements, not optional hardening.

- Phone number is an account identifier, not proof of identity. Never permit login with a phone number alone.
- Authenticate with Argon2id hashes. For this local-only product, the current superadmin password-view requirement is implemented as a separate AES-256-GCM ciphertext column; the random 32-byte key lives at `/etc/cloudgate/password.key` with mode `0600`, outside `/mnt/cloudgate`. Never store plaintext passwords, log passwords, or expose password viewing to ordinary admins.
- Serve credential entry and authenticated APIs only over HTTPS. Captive-portal bootstrap must not send passwords over plain HTTP.
- Use random, revocable, expiring sessions; store only hashed session tokens where practical. Apply login throttling and registration abuse controls.
- Keep Wi-Fi consent, storage consent, and privacy acknowledgement separate, versioned, timestamped, and revocable.
- Every file operation must derive the user identity from the server-validated session, not from a client-supplied path or user ID.
- Prevent path traversal, symlink escapes, archive bombs, oversized uploads, MIME spoofing, and quota races.
- Enforce quotas atomically while streaming uploads. Reject writes when the storage mount is missing or read-only.
- Guest firewall policy must block LuCI, SSH, ubus, private LANs, and all management ports.
- Never log passwords, session tokens, verification secrets, or file contents.
- Administrative actions affecting accounts or data require explicit authorization and audit records. Every superadmin password reveal is audited without recording the password itself.
- Provide backup/restore and safe disk-removal procedures before production use.

## Browser photo access

A browser portal cannot obtain blanket access to a phone's photo library from a consent checkbox. Users must explicitly select files through the browser's file picker. CloudGate must not claim background or automatic photo access.

## Local password vault

The login verifier remains Argon2id. A separate AES-256-GCM ciphertext is maintained only to support the explicitly requested local superadmin password-view function. The key is generated on first startup and stored at `/etc/cloudgate/password.key`; it is deliberately outside the user-data mount. Back up this key separately and protect it as a root-only secret. Losing the key does not prevent Argon2id login, but makes existing password copies unrecoverable. A full compromise of the router can expose both the database and key.

- Account closure is a request-and-review workflow. A user request only creates a pending marker; it never deletes the account or files. Only an administrator may approve or reject. Approval disables login and revokes sessions but retains all account and user data; rejection leaves the account active. Both decisions are audited.


## Authentication resource controls

Registration and login are protected by bounded process-local fixed-window counters. Registration is capped at five requests per socket source IP per hour. Login is capped at ten requests per source IP and eight attempts per phone per ten minutes. Forwarded IP headers are ignored because no trusted proxy is configured. Argon2 work is additionally limited to two concurrent operations to constrain memory pressure on the 512 MiB target router. These are per-process controls, not distributed limits, and reset on restart.


## Persistent data mount lifecycle

- Startup verifies that the configured data directory is an exact mount point before opening the database or file store. If the disk is absent at process startup, stateful APIs remain disabled; a mount-identity watcher detects when the intended mount appears and exits the process so procd can restart CloudGate and initialize against that disk without manual intervention.
- Every stateful `/auth`, `/admin`, and `/files` request rechecks the mount and private directory permissions. If the disk is unmounted, these routes fail closed with HTTP 503.
- The service records one mount identity before database initialization (mount ID, device number, filesystem root/type/source) and uses that same identity for readiness and every stateful API request. A background watcher exits the process if the mount disappears or its identity changes; procd then restarts it. The restarted process only initializes after verifying the currently mounted filesystem. A disk that appears after an unavailable startup is handled the same way.
- `/healthz` remains a process liveness check. `/readyz` requires initialized services, the same pinned mount identity recorded at startup, private storage-directory permissions, and a successful bounded SQLite ping. A replacement filesystem at the same path must not be reported ready; neither endpoint replaces the per-request guard.
- There remains a small time-of-check/time-of-use window between checking mountinfo and the filesystem operation. File operations are additionally anchored to directory file descriptors, but mount replacement/removal and kernel I/O failure behavior still require explicit target-device testing.


## Filesystem operation boundary

- Create/open/delete, upload staging/publication, startup staging cleanup, file listing, and quota reconciliation resolve the account directory through a pinned directory descriptor and use descriptor-relative operations with `O_NOFOLLOW`. Read opens use `O_NONBLOCK` before checking file type so a FIFO or other special entry cannot stall a download request.
- Upload publication uses a same-directory hard link via `/proc/self/fd/<dirfd>` to preserve no-replace semantics while remaining anchored to the pinned directory. Upload therefore requires procfs to be mounted; if it is unavailable, publication fails closed.
- Remaining path-based operations are limited to initial validation/opening of the configured storage root and non-request startup mount verification. Physical disk removal and filesystem behavior still require target-device testing.
- Uploads/deletes should fail closed on `EROFS`; `ENOSPC`/`EDQUOT` are reported as insufficient storage. `ENODEV`, `ENXIO`, `ESTALE`, and `EIO` are treated as storage-device unavailability by the file API. Validate these errno mappings on the target Linux/OpenWrt filesystem.
- `CreateFile` removes partial files and syncs the directory before returning an ordinary error. If removal or rollback sync cannot be confirmed, it returns `ErrStorageStateUncertain`; callers must retain quota until startup reconciliation measures actual disk usage.
- Hardware removal can still invalidate open descriptors and interrupt in-flight I/O. The service must return errors and never interpret them as successful persistence; physical unplug/replug testing remains mandatory.

- `SaveFile` releases a failed upload's quota reservation only after its staging entry has been removed and the account directory successfully synced. If staging cleanup or sync is uncertain, the reservation is retained; this intentionally prefers temporary over-counting to unaccounted disk usage. Startup reconciliation corrects the measured total before APIs are enabled.
- Mutating filesystem operations (`CreateFile`, `SaveFile`, and `RemoveFile`) take a bounded striped lock selected by account ID. The HTTP delete path uses `RemoveFileWithCallback` so the lock remains held through durable unlink and quota release; a concurrent same-account upload cannot observe the deleted file while its old quota charge is still present. If the database quota release fails, the file remains deleted and the charge is conservatively retained for startup reconciliation. The lock prevents same-account create/upload/delete races while usually allowing unrelated accounts to proceed concurrently (different accounts can occasionally share a stripe). The guarantee is process-local and assumes the service runs as a single instance; do not run multiple CloudGate server processes against the same data directory.
