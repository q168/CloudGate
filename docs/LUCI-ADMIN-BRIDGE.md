# LuCI administrator bridge

## Current state

The LuCI package exposes only the read-only `cloudgate.status` rpcd method. The Go package installs a separate `/usr/libexec/rpcd/cloudgate_admin` helper with twelve fixed methods. The helper is deliberately not added to the LuCI ACL. A first administrator view now exists in the source tree, but its menu entry depends on the not-yet-installed `luci-app-cloudgate-admin` ACL group, so it remains hidden and cannot call the helper until the later security gate is completed.

The first view implements HTTPS-only login, page-memory-only bearer token handling, forced initial password change, authenticated current-admin identity lookup, account listing, quota updates, administrator password resets, account-closure review (with applicant phone and request time), security-audit browsing, and logout. Superadmin sessions additionally see role-grant and audited password-reveal controls; ordinary admins do not see those controls. It does not persist credentials or tokens. It is not yet an enabled or validated management interface.

## Required trust model

- LuCI login/session and rpcd ACL are the first management boundary; only the trusted router-management group may invoke CloudGate administration methods. Guest Wi-Fi must never receive this ACL.
- Credential entry and all authenticated management traffic must be carried over HTTPS. The UI refuses administrator login when the page origin is not HTTPS. This client-side check is not a substitute for verified HTTPS termination at the router.
- The browser may hold only the current administrator's bearer token in page memory. No localStorage, sessionStorage, URLs, or persistent UCI storage.
- The bridge connects only to fixed loopback backend origin `http://127.0.0.1:9080`; no arbitrary URL, host, port, or filesystem path.
- The bridge exposes a fixed method-to-route allowlist, not a generic HTTP proxy.
- The backend validates bearer token, account status, role, and permissions on every request. rpcd ACL is not a substitute.
- Never log request bodies, Authorization headers, passwords, session tokens, or password-view responses. Sensitive responses are no-store.
- Logout revokes the server session and clears the in-memory token.
- Password reveal remains superadmin-only and must not be placed in ordinary account-list responses or ordinary-admin UI.

## Implemented helper surface (not ACL-exposed)

| rpcd method | Backend operation |
|---|---|
| `login` | `POST /auth/login` |
| `whoami` | `GET /admin/me` (returns current account ID and role) |
| `logout` | `POST /auth/logout` |
| `password_change` | `POST /auth/password` |
| `accounts` | `GET /admin/accounts` |
| `quota_set` | `PUT /admin/accounts/{id}/quota` |
| `password_reset` | `POST /admin/accounts/{id}/password` |
| `closures` | `GET /admin/closures` |
| `closure_review` | `POST /admin/closures/{id}/approve` or `reject` |
| `audit` | `GET /admin/audit` |
| `role_set` | `PUT /admin/accounts/{id}/role` |
| `password_reveal` | `GET /admin/accounts/{id}/password` |

## Browser view added but gated

`htdocs/luci-static/resources/view/cloudgate/admin.js` implements:
- HTTPS-only administrator login (HTTP is rejected before credentials are submitted).
- Bearer token kept only in the view's JavaScript memory; page reload drops it.
- Forced initial password change before loading administrator data.
- Account list, quota update (zero disables storage), administrator password reset with forced change, refresh, and logout.
- The view queries `GET /admin/me` after login and only renders role-grant and password-reveal controls when the authenticated role is `superadmin`.
- Password reveal requires an explicit confirmation, displays the returned password once in a browser alert, and is audited by the backend. It is never included in account-list data; ordinary admins cannot call the operation successfully.
- Role controls can grant `admin` or `superadmin`, or revoke either role back to a normal `user`; the backend enforces superadmin authorization and prevents demotion of the last active superadmin. Role changes and revocations are audited.

Role revocation deletes only the `account_roles` row; it does not disable the account or delete user data. A revoked administrator loses access on the next request because role authorization is checked server-side for every request. The final active superadmin cannot be revoked or demoted.

The menu entry is gated by the ACL group `luci-app-cloudgate-admin`, which is intentionally not defined yet. The current read-only status ACL remains unchanged. This is a source implementation only; it has not been browser-tested against the pinned LuCI revision and cannot be enabled until bridge tests, exact-target package compilation, rpcd discovery, ACL isolation, and HTTPS ingress validation pass.

## Verification gate

Tests have been authored but not yet run against the pinned OpenWrt build environment. Still pending: run bridge and backend Go tests; cross-compile with the exact RAX3000M firmware toolchain; verify rpcd plugin discovery and ACL behavior on-device; validate HTTPS termination and the UI; and perform end-to-end authorization checks. Do not expose the helper or create the admin ACL until these checks pass.
