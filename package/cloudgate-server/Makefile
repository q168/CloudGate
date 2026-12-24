include $(TOPDIR)/rules.mk

PKG_NAME:=cloudgate-server
PKG_VERSION:=0.1.0
PKG_RELEASE:=23
PKG_LICENSE:=Apache-2.0 BSD-3-Clause MIT
PKG_BUILD_DIR:=$(BUILD_DIR)/$(PKG_NAME)-$(PKG_VERSION)
PKG_BUILD_DEPENDS:=golang/host

# The Go package metadata must be set before golang-package.mk is included:
# that include selects the Go-specific Build/Configure and Build/Compile rules
# at parse time when GO_PKG is non-empty.
GO_PKG:=github.com/q168/CloudGate/cloudgate-server
GO_PKG_BUILD_PKG:=$(GO_PKG) $(GO_PKG)/cmd/cloudgate-admin

include $(INCLUDE_DIR)/package.mk
include $(TOPDIR)/feeds/packages/lang/golang/golang-package.mk

define Package/cloudgate-server
  SECTION:=utils
  CATEGORY:=Utilities
  TITLE:=CloudGate backend service
  DEPENDS:=$(GO_ARCH_DEPENDS)
endef

define Package/cloudgate-server/description
 CloudGate backend service with account authentication, administrator APIs,
 consent enforcement, quota accounting, and isolated per-account file storage.
 The HTTP listener is loopback-only by default; expose management access only
 through an authenticated and TLS-protected trusted management interface.
endef

define Build/Prepare
	mkdir -p $(PKG_BUILD_DIR)
	$(CP) ./src/. $(PKG_BUILD_DIR)/
endef

define Package/cloudgate-server/install
	$(INSTALL_DIR) $(1)/usr/bin
	$(INSTALL_BIN) $(GO_PKG_BUILD_BIN_DIR)/cloudgate-server $(1)/usr/bin/
	$(INSTALL_DIR) $(1)/usr/libexec/rpcd
	$(INSTALL_BIN) $(GO_PKG_BUILD_BIN_DIR)/cloudgate-admin $(1)/usr/libexec/rpcd/cloudgate_admin
	$(INSTALL_DIR) $(1)/etc/init.d
	$(INSTALL_BIN) ./files/cloudgate-server.init $(1)/etc/init.d/cloudgate-server
	$(INSTALL_DIR) $(1)/etc/config
	$(INSTALL_CONF) ./files/cloudgate-server.config $(1)/etc/config/cloudgate-server
endef

$(eval $(call GoBinPackage,cloudgate-server))
$(eval $(call BuildPackage,cloudgate-server))
