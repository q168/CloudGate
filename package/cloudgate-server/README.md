# cloudgate-server

Go backend package for CloudGate.

The current source contains:
- A loopback-only diagnostic HTTP server.
- Mainland mobile-number and password policy validation.
- Argon2id password hashing and verification.
- Random session-token and opaque UUID generation.
- A pinned SQLite driver, private database opening, initial schema and
  transactional migration runner.

Registration/login endpoints, session persistence, rate limiting, storage
APIs, HTTPS ingress and openNDS FAS are not implemented yet. The diagnostic
listener defaults to `127.0.0.1:9080`; do not change it to a guest-reachable
address.

The SQLite driver uses CGO and the upstream amalgamated SQLite source. The
OpenWrt Go build helper currently configures the target C cross-compiler;
verify this against the exact OpenWrt 25.12.7 source tree before claiming a
successful target build. Database startup must validate the external storage
mount before opening a database path.
