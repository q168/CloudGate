# LuCI administrator bridge

## Current state

The LuCI package intentionally exposes only the read-only `cloudgate.status` rpcd method. No browser code may call the backend listener directly: the listener is bound to `127.0.0.1:9080`, which is not a browser-reachable management endpoint. Do not broaden the status ACL as a shortcut.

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

## Planned method surface

| rpcd method | Backend operation | Required role |
|---|---|---|
| `login` | `POST /auth/login` | unauthenticated, HTTPS page only |
| `logout` | `POST /auth/logout` | valid session |
| `accounts` | `GET /admin/accounts` | admin or superadmin |
| `quota_set` | `PUT /admin/accounts/{id}/quota` | admin or superadmin |
| `password_reset` | `POST /admin/accounts/{id}/password` | admin or superadmin |
| `closures` | `GET /admin/closures` | admin or superadmin |
| `closure_review` | `POST /admin/closures/{id}/approve` or `reject` | admin or superadmin |
| `audit` | `GET /admin/audit` | admin or superadmin |
| `role_set` | `PUT /admin/accounts/{id}/role` | superadmin |
| `password_reveal` | `GET /admin/accounts/{id}/password` | superadmin |

The bridge must not expose file-content endpoints, arbitrary backend paths, account registration, bootstrap operations, or generic shell execution.

## Implementation gate

Before enabling write controls, verify the exact OpenWrt rpcd exec-plugin input/output protocol, the installed `uclient-fetch` capabilities or a dedicated Go helper build, JSON escaping, error propagation, and package installation permissions against the pinned firmware toolchain. Add bridge-level tests for allowlist rejection, malformed JSON, oversized input, token forwarding, and absence of secret logging. Until those checks are implemented and tested, keep the existing read-only status ACL unchanged.
