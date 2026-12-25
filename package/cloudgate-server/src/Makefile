.PHONY: compile

compile:
	@test -f go.mod
	@mkdir -p "$(GO_PKG_BUILD_BIN_DIR)"
	go build -v -buildvcs=false -trimpath -ldflags "all=-linkmode external -extldflags '$(GO_EXTLD_FLAGS)'" -installsuffix "$(GOARM64)" -o "$(GO_PKG_BUILD_BIN_DIR)/cloudgate-server" .
	go build -v -buildvcs=false -trimpath -ldflags "all=-linkmode external -extldflags '$(CGO_LDFLAGS)'" -installsuffix "$(GOARM64)" -o "$(GO_PKG_BUILD_BIN_DIR)/cloudgate-admin" ./cmd/cloudgate-admin
