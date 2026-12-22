include $(TOPDIR)/rules.mk

LUCI_TITLE:=CloudGate administration
LUCI_DEPENDS:=+luci-base +rpcd
LUCI_PKGARCH:=all
PKG_VERSION:=0.1.0
PKG_RELEASE:=2

include ../../luci.mk

define Package/luci-app-cloudgate/install
	$(INSTALL_DIR) $(1)/usr/libexec/rpcd
	$(INSTALL_BIN) ./root/usr/libexec/rpcd/cloudgate $(1)/usr/libexec/rpcd/cloudgate
	$(INSTALL_DIR) $(1)/usr/share/rpcd/acl.d
	$(INSTALL_DATA) ./root/usr/share/rpcd/acl.d/luci-app-cloudgate.json $(1)/usr/share/rpcd/acl.d/luci-app-cloudgate.json
	$(INSTALL_DIR) $(1)/usr/share/luci/menu.d
	$(INSTALL_DATA) ./root/usr/share/luci/menu.d/luci-app-cloudgate.json $(1)/usr/share/luci/menu.d/luci-app-cloudgate.json
	$(INSTALL_DIR) $(1)/www/luci-static/resources/view/cloudgate
	$(INSTALL_DATA) ./htdocs/luci-static/resources/view/cloudgate/status.js $(1)/www/luci-static/resources/view/cloudgate/status.js
endef
