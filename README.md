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

The repository now includes the initial account persistence layer, bearer-session login/logout, administrator account/password operations, encrypted local password viewing for the superadmin, and audit records. Registration HTTP endpoints, rate limiting, HTTPS ingress, LuCI screens, openNDS integration, and the cloud-drive API remain under development. These are not yet a complete deployable product.

See [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md) for milestones and acceptance criteria.

## Safety

Do not expose the management interface or storage service to the guest network. Do not deploy password authentication over plain HTTP. Back up the external disk before testing filesystem or migration operations.
