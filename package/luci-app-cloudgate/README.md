# luci-app-cloudgate

Initial LuCI administration package for CloudGate.

## Current screen

The **System → CloudGate** page is a read-only service overview. It reports:
- Whether cloudgate-server is enabled in UCI.
- Whether the backend process is running.
- Whether /mnt/cloudgate is an actual mount point.

The page uses a dedicated rpcd exec plugin and a read-only ACL. It does not expose the backend HTTP API, account credentials, or storage files to browser JavaScript. The backend remains bound to loopback, and the guest network must not be granted the luci-app-cloudgate ACL.

The Go package now contains a separate fixed-route rpcd helper for the first administrator operations, but the helper is not included in this package's ACL and is not callable by browser users yet. The current screen remains read-only.\n\nThis is deliberately a first UI milestone. Account, quota, consent, and portal management screens will be connected only after a separately authenticated administrator RPC bridge is implemented; the read-only status page does not pretend those operations are available. The bridge trust model and implementation gates are documented in [`docs/LUCI-ADMIN-BRIDGE.md`](../../docs/LUCI-ADMIN-BRIDGE.md).
