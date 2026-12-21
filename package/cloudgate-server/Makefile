include $(TOPDIR)/rules.mk

PKG_NAME:=cloudgate-server
PKG_VERSION:=0.1.0
PKG_RELEASE:=1
PKG_LICENSE:=Apache-2.0
PKG_BUILD_DIR:=$(BUILD_DIR)/$(PKG_NAME)

include $(INCLUDE_DIR)/package.mk
include $(INCLUDE_DIR)/golang-package.mk

define Package/cloudgate-server
  SECTION:=utils
  CATEGORY:=Utilities
  TITLE:=CloudGate backend service
  DEPENDS:=$(GO_ARCH_DEPENDS)
endef

define Package/cloudgate-server/description
 CloudGate diagnostic backend foundation. Account, portal, and storage APIs
 are not yet implemented in this milestone.
endef

define Build/Prepare
	$(call Build/Prepare/Default)
	$(CP) ./src/* $(PKG_BUILD_DIR)/
endef

define Build/Compile
	$(call GoPackage/Build/Compile)
endef

define Package/cloudgate-server/install
	$(INSTALL_DIR) $(1)/usr/bin
	$(INSTALL_BIN) $(GO_BUILD_BIN_DIR)/cloudgate-server $(1)/usr/bin/
	$(INSTALL_DIR) $(1)/etc/init.d
	$(INSTALL_BIN) ./files/cloudgate-server.init $(1)/etc/init.d/cloudgate-server
	$(INSTALL_DIR) $(1)/etc/config
	$(INSTALL_CONF) ./files/cloudgate-server.config $(1)/etc/config/cloudgate-server
endef

$(eval $(call BuildPackage,cloudgate-server))
