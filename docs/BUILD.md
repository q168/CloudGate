# Build notes

CloudGate has not yet been cross-compiled against an OpenWrt 25.12.7 build tree. The package recipes are scaffolding and must be validated against the exact source tree before an IPK is declared usable.

## Required validation

1. Check out the exact OpenWrt 25.12.7 source and the RAX3000M device configuration used for the target image.
2. Confirm the Go feed/toolchain version and package include paths in that tree.
3. Add this repository's `package/` directory to the build using a reproducible local-feed or package-feed configuration.
4. Run `make defconfig`, select `cloudgate-server` and `luci-app-cloudgate`, then compile each package.
5. Install the resulting IPKs on a test RAX3000M image; verify init behavior and loopback-only binding.
6. Record the exact source revision, target/subtarget, architecture, package hashes, and test results.

Do not install an IPK built for a different OpenWrt release or target architecture.
