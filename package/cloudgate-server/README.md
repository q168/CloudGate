# cloudgate-server

Go backend package for CloudGate.

The current source is an intentionally small diagnostic-service foundation. It does **not** yet implement accounts, password authentication, consent, file APIs, or openNDS FAS. Those features will be added behind the security requirements in `docs/SECURITY.md`.

The diagnostic listener defaults to `127.0.0.1:9080`; do not change it to a guest-reachable address.
