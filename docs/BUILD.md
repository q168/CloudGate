# Build notes

CloudGate has not yet been cross-compiled against an OpenWrt 25.12.7 build tree. The package recipes are scaffolding and must be validated against the exact source tree before an IPK is declared usable.

The Go server pins `golang.org/x/crypto v0.41.0` for Argon2id and
`github.com/mattn/go-sqlite3 v1.14.24` for SQLite. The SQLite driver uses
CGO and its upstream amalgamated SQLite source; the OpenWrt Go build helper
currently exports `CGO_ENABLED=1` and the target C compiler. Confirm this in
the exact 25.12.7 source tree, including whether the target linker flags
succeed for the RAX3000M toolchain.

## Required validation

1. Check out the exact OpenWrt 25.12.7 source and the RAX3000M device configuration used for the target image.
2. Confirm the Go feed/toolchain version, Go package include paths, CGO settings and target C compiler in that tree.
3. Add this repository's `package/` directory to the build using a reproducible local-feed or package-feed configuration.
4. Run `make defconfig`, select `cloudgate-server` and `luci-app-cloudgate`, then compile each package.
5. Run `go test ./...` in the server source directory using the selected Go toolchain and pinned module checksums.
6. Install the resulting IPKs on a test RAX3000M image; verify init behavior, loopback-only binding, SQLite open/migration and database permissions.
7. Benchmark Argon2id latency and peak memory on the actual device under concurrent login load.
8. Record the exact source revision, target/subtarget, architecture, package hashes, and test results.

Do not install an IPK built for a different OpenWrt release or target architecture.
