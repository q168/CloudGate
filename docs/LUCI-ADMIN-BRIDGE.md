# LuCI administrator bridge

## Current state

The LuCI package still exposes only the read-only `cloudgate.status` rpcd method. The Go package now builds and installs a separate `/usr/libexec/rpcd/cloudgate_admin` executable helper. Its current implementation supports eleven fixed methods: `login`, `logout`, `password_change`, `accounts`, `quota_set`, `password_reset`, `closures`, `closure_review`, `audit`, `role_set`, and `password_reveal`, forwarding them to fixed backend routes. The helper is deliberately not added to the LuCI ACL yet, so browser callers cannot invoke it. No browser code may call the backend listener directly: the listener is bound to `127.0.0.1:9080`, which is not a browser-reachable management endpoint. Do not broaden the status ACL as a shortcut.

## Required trust model

The future bridge must preserve these boundaries:

- LuCI login/session and rpcd ACL are the first management boundary; only the trusted router-management group may invoke CloudGate administration methods. Guest Wi-Fi must never receive this ACL.
- Credential entry and all authenticated management traffic must be carried over HTTPS. The UI must refuse administrator login when the page origin is not HTTPS. Do not silently downgrade to HTTP.
- The browser may hold only the current administrator's short-lived bearer token in page memory. Do not put bearer tokens, passwords, or decrypted password copies in localStorage, sessionStorage, URLs, or persistent UCI configuration. A page reload must discard the in-memory token.
- The bridge must connect only to the fixed loopback backend origin `http://127.0.0.1:9080`; callers must never supply an arbitrary URL, host, port, or filesystem path.
- The bridge must expose a fixed method-to-route allowlist, not a generic HTTP proxy. Validate method, path parameters, request size, and JSON shape before forwarding.
- The backend remains the authorization authority. It must validate the bearer token, account status, role, and consent on every request. rpcd ACL is not a substitute for backend authorization.
- Never log request bodies, Authorization headers, passwords, session tokens, or password-view responses. Responses containing credentials or account data must be marked no-store.
- Logout must revoke the server session, clear the browser's in-memory token, and return no token in the response.
- Password reveal remains a separate superadmin-only operation and must not be exposed through a general account-list response or ordinary-admin UI.

## Implemented helper surface (not yet ACL-exposed)

| rpcd method | Backend operation | Current state |
|---|---|---|
| `login` | `POST /auth/login` | Implemented in helper; not ACL-exposed |
| `logout` | `POST /auth/logout` | Implemented in helper; not ACL-exposed |
| `password_change` | `POST /auth/password` | Implemented in helper; not ACL-exposed |
| `accounts` | `GET /admin/accounts` | Implemented in helper; not ACL-exposed |
| `quota_set` | `PUT /admin/accounts/{id}/quota` | Implemented in helper; not ACL-exposed |
| `password_reset` | `POST /admin/accounts/{id}/password` | Implemented in helper; not ACL-exposed |
| `closures` | `GET /admin/closures` | Implemented in helper; not ACL-exposed |
| `closure_review` | `POST /admin/closures/{id}/approve` or `/reject` | Implemented in helper; not ACL-exposed |
| `audit` | `GET /admin/audit` | Implemented in helper; not ACL-exposed |
| `role_set` | `PUT /admin/accounts/{id}/role` | Implemented in helper; not ACL-exposed |
| `password_reveal` | `GET /admin/accounts/{id}/password` | Implemented in helper; not ACL-exposed |

The helper rejects unknown methods and JSON fields, caps input at 8 KiB and output at 1 MiB, uses a fixed loopback origin, disables proxy environment use and redirects, and avoids logging request or response bodies. Unit tests cover the method list, malformed/unknown/oversized input, login forwarding, bearer forwarding, pagination bounds, all eight administrator route mappings, ID/role/decision/quota validation, and suppression of backend error bodies. These tests have been authored but have not yet been run against the pinned OpenWrt build environment.

## Planned method surface

| rpcd method | Backend operation | Required role |
|---|---|---|
| `login` | `POST /auth/login` | unauthenticated, HTTPS page only |
| `logout` | `POST /auth/logout` | valid session |
| `password_change` | `POST /auth/password` | valid session; permits forced initial password change |
| `accounts` | `GET /admin/accounts` | admin or superadmin |
| `quota_set` | `PUT /admin/accounts/{id}/quota` | admin or superadmin |
| `password_reset` | `POST /admin/accounts/{id}/password` | admin or superadmin |
| `closures` | `GET /admin/closures` | admin or superadmin |
| `closure_review` | `POST /admin/closures/{id}/approve` or `reject` | admin or superadmin |
| `audit` | `GET /admin/audit` | admin or superadmin |
| `role_set` | `PUT /admin/accounts/{id}/role` | superadmin |
| `password_reveal` | `GET /admin/accounts/{id}/password` | superadmin |

All listed administrator operations are now routed by the helper, but authorization remains enforced by the backend on every call. `role_set` and `password_reveal` still require superadmin authorization in the backend. The helper's method allowlist is not a grant of privileges. The bridge must not expose file-content endpoints, arbitrary backend paths, account registration, bootstrap operations, or generic shell execution.

## Implementation gate

Upstream rpcd source confirms the exec-plugin contract: `list` advertises a JSON method signature, while `call <method>` receives JSON on stdin and returns a JSON object on stdout. The OpenWrt Go package recipe supports multiple build targets, and the helper is now included as a second target. Still pending: compile the package with the exact pinned RAX3000M firmware toolchain; run bridge and backend tests; verify rpcd plugin discovery and ACL behavior on-device; build the LuCI login/admin screens with HTTPS enforcement and in-memory token handling; and complete end-to-end verification. Until those checks pass, keep the existing read-only status ACL unchanged and do not expose the helper to browser users.
