# CloudGate architecture

## Trust boundaries

1. **Guest Wi-Fi**: clients begin in an isolated guest network. Firewall policy denies access to router administration, private LANs, and storage endpoints.
2. **Captive portal**: openNDS controls network authorization. CloudGate will implement the authentication/FAS side only after the installed openNDS version, FAS protocol, gateway configuration, and HTTPS reachability have been verified on the target image.
3. **Account service**: owns registration, password verification, sessions, consent records, and account status.
4. **Storage service**: authorizes every operation against the authenticated account and maps opaque user IDs to directories below the configured data root.
5. **LuCI**: administrator-only configuration and operations. It must not expose guest user file contents by default.

## Authentication sequence

- A guest device is redirected to the portal.
- The user registers or signs in with a mainland China mobile-number identifier and a password.
- Registration validates `^1[3-9][0-9]{9}$`, but does not claim to verify ownership of that number.
- The user separately accepts the Wi-Fi terms, storage terms, and privacy notice. Store the exact agreement version and timestamp for each grant.
- The account service issues a short-lived session.
- The portal adapter requests openNDS authorization using the documented FAS flow for the installed version.
- Storage API requests independently validate the account session and storage consent. Wi-Fi authorization alone never grants file access.

## Storage layout

Use an immutable internal user UUID, never a phone number, as the filesystem directory name:

```
/mnt/cloudgate/
  database/
  users/<user-uuid>/
    Photos/
    Videos/
    Files/
  backups/
```

The configured root must be on persistent mounted storage. Startup readiness must fail closed if the expected disk is absent. Never silently fall back to the router overlay or /tmp.

## Resource constraints

- Stream uploads and downloads; never buffer entire videos in RAM.
- Enforce request-body, per-file, and per-user quota limits server-side.
- Use bounded concurrency and timeouts suitable for the RAX3000M.
- Keep the initial service independent of heavyweight NAS stacks.
- Use a database migration mechanism before shipping persistent account data.

## Deployment topology

The first implementation binds its diagnostic HTTP listener to loopback only. A later portal/API listener must be exposed only through an explicitly configured trusted path, protected by HTTPS and firewall rules. Do not expose the diagnostic endpoints to guest clients.
