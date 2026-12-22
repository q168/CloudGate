# CloudGate（云门）

**Your Network. Your Private Cloud.**

CloudGate is an OpenWrt add-on for captive Wi-Fi access, account management, and private browser-based file storage.

## Target platform

- OpenWrt 25.12.7
- CMCC RAX3000M / MediaTek MT7981B (Filogic)
- Go backend service: `cloudgate-server`
- LuCI application: `luci-app-cloudgate`
- Captive portal integration: openNDS (planned integration; verify the exact version and FAS interface against the target image)
- Default data directory: `/mnt/cloudgate`

## Product requirements

- Mainland China mobile number format validation: `^1[3-9][0-9]{9}$`; no SMS is sent.
- Account registration requires a password. A phone number alone is not authentication.
- Wi-Fi access authorization and private-file authorization are separate grants.
- Users explicitly select files in the browser before upload. CloudGate does not silently read a phone's photo library.
- Each account receives an isolated storage directory. Administrators control per-user quotas and global upload limits.
- User data must remain on persistent external storage, not the router's temporary filesystem.
- Unauthenticated guest clients must not reach LuCI, SSH, storage APIs, or other private LAN devices.

## Repository layout

```
package/
  cloudgate-server/     Go service OpenWrt package
  luci-app-cloudgate/   LuCI administration application
docs/
  ARCHITECTURE.md
  SECURITY.md
  DEVELOPMENT.md
```

## Development status

The repository now includes SQLite-backed registration and bearer-session authentication, independent consent records, login throttling, administrator account/password/quota/role operations, account-closure review, audited superadmin password viewing, and a per-account file API with quota accounting. The LuCI package currently provides a read-only service status page; its administrator RPC bridge is specified but not yet implemented. HTTPS ingress, openNDS integration, full cloud-drive UX (folders, rename, previews and streaming playback), cross-compilation, and on-device validation remain incomplete. This is an active development repository, not yet a complete deployable product.

See [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md), [docs/SECURITY.md](docs/SECURITY.md), and [docs/LUCI-ADMIN-BRIDGE.md](docs/LUCI-ADMIN-BRIDGE.md) for implementation status and security requirements.

## Safety

Do not expose the management interface or storage service to the guest network. Do not deploy password authentication over plain HTTP. Back up the external disk before testing filesystem or migration operations.
