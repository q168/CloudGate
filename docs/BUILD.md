# Build notes

CloudGate has not yet been cross-compiled against an OpenWrt 25.12.7 build tree. The package recipes are scaffolding and must be validated against the exact source tree before an IPK is declared usable.

The Go server pins `golang.org/x/crypto v0.41.0` for Argon2id. Its upstream module declares Go 1.23.0 compatibility. The SQLite schema and transactional migration runner are implemented, but no SQLite driver is selected or registered yet. Do not enable account endpoints until driver behavior, filesystem durability, and target performance have been validated.

## Required validation

1. Check out the exact OpenWrt 25.12.7 source and the RAX3000M device configuration used for the target image.
2. Confirm the Go feed/toolchain version and package include paths in that tree.
3. Add this repository's `package/` directory to the build using a reproducible local-feed or package-feed configuration.
4. Run `make defconfig`, select `cloudgate-server` and `luci-app-cloudgate`, then compile each package.
5. Run `go test ./...` in the server source directory using the selected Go toolchain and pinned module checksums.
6. Install the resulting IPKs on a test RAX3000M image; verify init behavior and loopback-only binding.
7. Benchmark Argon2id latency and peak memory on the actual device under concurrent login load.
8. Record the exact source revision, target/subtarget, architecture, package hashes, and test results.

Do not install an IPK built for a different OpenWrt release or target architecture.
