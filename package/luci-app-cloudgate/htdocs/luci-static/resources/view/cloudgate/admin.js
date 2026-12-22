'use strict';
'require view';
'require rpc';
'require ui';
'require form';

var call = function(method, params, expect) {
	return rpc.declare({
		object: 'cloudgate_admin',
		method: method,
		params: params,
		expect: expect || {}
	});
};

var loginRPC = call('login', [ 'phone', 'password' ]);
var logoutRPC = call('logout', [ 'token' ]);
var changePasswordRPC = call('password_change', [ 'token', 'password' ]);
var accountsRPC = call('accounts', [ 'token', 'limit', 'offset' ], { accounts: [] });
var quotaRPC = call('quota_set', [ 'token', 'account_id', 'quota_bytes' ]);
var resetRPC = call('password_reset', [ 'token', 'account_id', 'password', 'force_change' ]);

return view.extend({
	load: function() {
		return Promise.resolve({});
	},

	render: function() {
		var token = null;
		var forcePasswordChange = false;
		var root = E('div', { 'class': 'cbi-map' });
		var content = E('div', {});
		var notice = E('div', { 'class': 'alert-message' });
		var self = this;

		function message(text, isError) {
			notice.textContent = text || '';
			notice.className = isError ? 'alert-message error' : 'alert-message';
		}

		function field(label, type, name) {
			var input = E('input', { 'type': type || 'text', 'name': name, 'class': 'cbi-input-text' });
			return { node: E('div', { 'class': 'cbi-value' }, [
				E('label', { 'class': 'cbi-value-title' }, label),
				E('div', { 'class': 'cbi-value-field' }, [ input ])
			]), input: input };
		}

		function button(label, handler, style) {
			return E('button', {
				'class': 'btn ' + (style || 'cbi-button-action'),
				'click': ui.createHandlerFn(self, handler)
			}, label);
		}

		function renderLogin() {
			content.replaceChildren();
			var phone = field(_('Phone number'), 'tel', 'phone');
			var password = field(_('Password'), 'password', 'password');
			content.appendChild(E('h3', {}, _('Administrator sign in')));
			content.appendChild(E('p', {}, _('Administrator credentials are sent only over HTTPS. The session token remains in this page memory and is cleared on reload.')));
			content.appendChild(phone.node);
			content.appendChild(password.node);
			content.appendChild(button(_('Sign in'), function() {
				if (location.protocol !== 'https:') {
					message(_('Login blocked: open LuCI through HTTPS. HTTP fallback is not permitted.'), true);
					return;
				}
				message(_('Signing in…'));
				return loginRPC(phone.input.value, password.input.value).then(function(result) {
					if (!result || !result.token) throw new Error(_('Invalid login response'));
					token = result.token;
					forcePasswordChange = !!result.force_password_change;
					password.input.value = '';
					if (forcePasswordChange) renderPasswordChange();
					else loadAccounts();
				}).catch(function(err) {
					token = null;
					message(err.message || _('Sign-in failed'), true);
				});
			}));
		}

		function clearSession() {
			var current = token;
			token = null;
			forcePasswordChange = false;
			content.replaceChildren();
			if (current) return logoutRPC(current).catch(function() {}).then(renderLogin);
			renderLogin();
		}

		function renderPasswordChange() {
			content.replaceChildren();
			var password = field(_('New password (12–128 bytes)'), 'password', 'new-password');
			content.appendChild(E('h3', {}, _('Change temporary password')));
			content.appendChild(E('p', {}, _('You must change the temporary password before accessing administration.')));
			content.appendChild(password.node);
			content.appendChild(button(_('Update password'), function() {
				return changePasswordRPC(token, password.input.value).then(function() {
					password.input.value = '';
					forcePasswordChange = false;
					message(_('Password changed.'));
					loadAccounts();
				}).catch(function(err) { message(err.message || _('Password change failed'), true); });
			}));
			content.appendChild(button(_('Cancel and sign out'), clearSession, 'cbi-button'));
		}

		function renderAccounts(items) {
			content.replaceChildren();
			content.appendChild(E('h3', {}, _('Account management')));
			content.appendChild(E('p', {}, _('Quota 0 means storage is disabled for that account. Changes are recorded in the security audit log.')));
			content.appendChild(button(_('Refresh'), loadAccounts, 'cbi-button'));
			content.appendChild(button(_('Sign out'), clearSession, 'cbi-button-negative'));
			var table = E('table', { 'class': 'table' }, [
				E('tr', { 'class': 'tr table-titles' }, [
					E('th', { 'class': 'th' }, _('Phone')),
					E('th', { 'class': 'th' }, _('Status / role')),
					E('th', { 'class': 'th' }, _('Used / quota (bytes)')),
					E('th', { 'class': 'th' }, _('Actions'))
				])
			]);
			(items || []).forEach(function(account) {
				var quota = E('input', { 'type': 'number', 'min': '0', 'step': '1', 'value': String(account.quota_bytes || 0), 'class': 'cbi-input-text' });
				var newPassword = E('input', { 'type': 'password', 'placeholder': _('New password (12–128 bytes)'), 'class': 'cbi-input-text' });
				var actions = E('div', {}, [
					quota,
					button(_('Save quota'), function() {
						var value = Number(quota.value);
						if (!Number.isSafeInteger(value) || value < 0) { message(_('Enter a valid non-negative quota.'), true); return; }
						return quotaRPC(token, account.id, value).then(function() { message(_('Quota updated.')); loadAccounts(); })
							.catch(function(err) { message(err.message || _('Quota update failed'), true); });
					}, 'cbi-button'),
					newPassword,
					button(_('Reset password'), function() {
						if (newPassword.value.length < 12 || newPassword.value.length > 128) { message(_('Password must be 12–128 bytes.'), true); return; }
						return resetRPC(token, account.id, newPassword.value, true).then(function() {
							newPassword.value = '';
							message(_('Password reset. The user must change it at next sign-in.'));
						}).catch(function(err) { message(err.message || _('Password reset failed'), true); });
					}, 'cbi-button')
				]);
				table.appendChild(E('tr', { 'class': 'tr' }, [
					E('td', { 'class': 'td' }, account.phone || ''),
					E('td', { 'class': 'td' }, (account.status || '') + ' / ' + (account.role || _('user'))),
					E('td', { 'class': 'td' }, String(account.used_bytes || 0) + ' / ' + String(account.quota_bytes || 0)),
					E('td', { 'class': 'td' }, actions)
				]));
			});
			content.appendChild(table);
		}

		function loadAccounts() {
			if (!token) return renderLogin();
			message(_('Loading accounts…'));
			return accountsRPC(token, 100, 0).then(function(result) {
				renderAccounts(result.accounts || []);
				message(_('Account list loaded.'));
			}).catch(function(err) {
				if (err && (err.code === 6 || /denied|forbidden|unauthorized/i.test(err.message || ''))) {
					message(_('Session expired or access denied. Please sign in again.'), true);
					clearSession();
					return;
				}
				message(err.message || _('Unable to load accounts'), true);
			});
		}

		root.appendChild(E('h2', {}, _('CloudGate administration')));
		root.appendChild(notice);
		root.appendChild(content);
		renderLogin();
		return root;
	}
});
