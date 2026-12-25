.PHONY: compile

compile:
	@test -f go.mod
	@mkdir -p "$(GO_PKG_BUILD_BIN_DIR)"
	$(GO_PKG_VARS) go build $(GO_PKG_INSTALL_ARGS) -o "$(GO_PKG_BUILD_BIN_DIR)/cloudgate-server" .
	$(GO_PKG_VARS) go build $(GO_PKG_INSTALL_ARGS) -o "$(GO_PKG_BUILD_BIN_DIR)/cloudgate-admin" ./cmd/cloudgate-admin
