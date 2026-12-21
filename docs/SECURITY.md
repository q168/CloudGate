# Security requirements

These are release-blocking requirements, not optional hardening.

- Phone number is an account identifier, not proof of identity. Never permit login with a phone number alone.
- Store password hashes using a reviewed password-hashing implementation (Argon2id preferred); never store plaintext passwords or invent a custom hash.
- Serve credential entry and authenticated APIs only over HTTPS. Captive-portal bootstrap must not send passwords over plain HTTP.
- Use random, revocable, expiring sessions; store only hashed session tokens where practical. Apply login throttling and registration abuse controls.
- Keep Wi-Fi consent, storage consent, and privacy acknowledgement separate, versioned, timestamped, and revocable.
- Every file operation must derive the user identity from the server-validated session, not from a client-supplied path or user ID.
- Prevent path traversal, symlink escapes, archive bombs, oversized uploads, MIME spoofing, and quota races.
- Enforce quotas atomically while streaming uploads. Reject writes when the storage mount is missing or read-only.
- Guest firewall policy must block LuCI, SSH, ubus, private LANs, and all management ports.
- Never log passwords, session tokens, verification secrets, or file contents.
- Administrative actions affecting accounts or data require explicit authorization and audit records.
- Provide backup/restore and safe disk-removal procedures before production use.

## Browser photo access

A browser portal cannot obtain blanket access to a phone's photo library from a consent checkbox. Users must explicitly select files through the browser's file picker. CloudGate must not claim background or automatic photo access.
