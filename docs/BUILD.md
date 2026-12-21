# Build notes

CloudGate has not yet been cross-compiled against an OpenWrt 25.12.7 build tree. The package recipes are scaffolding and must be validated against the exact source tree before an IPK is declared usable.

The current account package code uses only the Go standard library. The initial SQLite schema is a migration specification only; it is not yet wired to a database driver or runner. Argon2id and SQLite dependencies must be selected at pinned versions, reviewed for license, target compatibility, memory use, and reproducible module fetching before they are added to the firmware package.

## Required validation

1. Check out the exact OpenWrt 25.12.7 source and the RAX3000M device configuration used for the target image.
2. Confirm the Go feed/toolchain version and package include paths in that tree.
3. Add this repository's `package/` directory to the build using a reproducible local-feed or package-feed configuration.
4. Run `make defconfig`, select `cloudgate-server` and `luci-app-cloudgate`, then compile each package.
5. Run `go test ./...` in the server source directory using the selected Go toolchain.
6. Install the resulting IPKs on a test RAX3000M image; verify init behavior and loopback-only binding.
7. Record the exact source revision, target/subtarget, architecture, package hashes, and test results.

Do not install an IPK built for a different OpenWrt release or target architecture.
