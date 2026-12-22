'use strict';
'require view';
'require rpc';
'require ui';

var callStatus = rpc.declare({
	object: 'cloudgate',
	method: 'status',
	expect: { enabled: false, running: false, data_mounted: false }
});

return view.extend({
	load: function() { return callStatus(); },
	render: function(status) {
		var rows = [
			[ _('Service configured'), status.enabled ? _('Enabled') : _('Disabled') ],
			[ _('Backend process'), status.running ? _('Running') : _('Stopped') ],
			[ _('Cloud storage mount'), status.data_mounted ? _('Mounted') : _('Not mounted') ]
		];
		return E('div', { 'class': 'cbi-map' }, [
			E('h2', {}, _('CloudGate')),
			E('p', {}, _('Read-only service status. Keep LuCI and rpcd access on the trusted management network.')),
			E('div', { 'class': 'table' }, [
				E('div', { 'class': 'tr table-titles' }, [
					E('div', { 'class': 'th' }, _('Component')),
					E('div', { 'class': 'th' }, _('Status'))
				]),
				rows.map(function(row) {
					return E('div', { 'class': 'tr' }, [ E('div', { 'class': 'td' }, row[0]), E('div', { 'class': 'td' }, row[1]) ]);
				})
			]),
			E('p', { 'class': 'cbi-page-actions' }, [
				E('button', {
					'class': 'btn cbi-button cbi-button-action',
					'click': ui.createHandlerFn(this, function() {
						return callStatus().then(function(next) {
							var node = document.querySelector('.cbi-map');
							if (node) node.replaceWith(this.render(next));
						}.bind(this));
					})
				}, _('Refresh'))
			])
		]);
	}
});
