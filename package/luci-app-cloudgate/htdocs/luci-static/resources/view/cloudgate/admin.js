'use strict';
'require view';
'require rpc';
'require ui';

function rpcCall(method, params, expect) {
	return rpc.declare({ object: 'cloudgate_admin', method: method, params: params, expect: expect || {} });
}

var loginRPC = rpcCall('login', [ 'phone', 'password' ]);
var logoutRPC = rpcCall('logout', [ 'token' ]);
var changePasswordRPC = rpcCall('password_change', [ 'token', 'password' ]);
var identityRPC = rpcCall('whoami', [ 'token' ]);
var roleRPC = rpcCall('role_set', [ 'token', 'account_id', 'role' ]);
var revealRPC = rpcCall('password_reveal', [ 'token', 'account_id' ]);
var accountsRPC = rpcCall('accounts', [ 'token', 'limit', 'offset' ], { accounts: [] });
var quotaRPC = rpcCall('quota_set', [ 'token', 'account_id', 'quota_bytes' ]);
var resetRPC = rpcCall('password_reset', [ 'token', 'account_id', 'password', 'force_change' ]);
var closuresRPC = rpcCall('closures', [ 'token' ], { requests: [] });
var reviewClosureRPC = rpcCall('closure_review', [ 'token', 'request_id', 'decision' ]);
var auditRPC = rpcCall('audit', [ 'token', 'limit', 'offset' ], { events: [] });

function utf8ByteLength(value) {
	return unescape(encodeURIComponent(value)).length;
}

function checked(result) {
	if (result && result.status && result.status >= 400)
		throw new Error(_('Request rejected (HTTP %d)').format(result.status));
	return result || {};
}

return view.extend({
	load: function() { return Promise.resolve({}); },

	render: function() {
		var token = null;
		var identity = null;
		var root = E('div', { 'class': 'cbi-map' });
		var content = E('div', {});
		var notice = E('div', { 'class': 'alert-message' });
		var self = this;

		function message(value, isError) {
			notice.textContent = value || '';
			notice.className = isError ? 'alert-message error' : 'alert-message';
		}

		function field(label, type, placeholder) {
			var input = E('input', { 'type': type || 'text', 'placeholder': placeholder || '', 'class': 'cbi-input-text' });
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

		function requireHTTPS() {
			if (location.protocol === 'https:') return true;
			message(_('Administrator login is disabled over HTTP. Configure trusted HTTPS for LuCI first.'), true);
			return false;
		}

		function renderLogin() {
			content.replaceChildren();
			var phone = field(_('Phone number'), 'tel');
			var password = field(_('Password'), 'password');
			content.appendChild(E('h3', {}, _('Administrator sign in')));
			content.appendChild(E('p', {}, _('The session token is held only in this page memory and is cleared on reload.')));
			content.appendChild(phone.node);
			content.appendChild(password.node);
			content.appendChild(button(_('Sign in'), function() {
				if (!requireHTTPS()) return;
				message(_('Signing in…'));
				return loginRPC(phone.input.value, password.input.value).then(function(raw) {
					var result = checked(raw);
					if (!result.token) throw new Error(_('Invalid credentials or login response'));
					token = result.token;
					password.input.value = '';
					if (result.force_password_change) renderPasswordChange();
					else renderHome();
				}).catch(function(err) {
					token = null;
					password.input.value = '';
					message(err.message || _('Sign-in failed'), true);
				});
			}));
		}

		function signOut() {
			var current = token;
			token = null;
			identity = null;
			content.replaceChildren();
			if (!current) return renderLogin();
			return logoutRPC(current).then(checked).catch(function() {}).then(renderLogin);
		}

		function renderPasswordChange() {
			content.replaceChildren();
			var password = field(_('New password (12–128 UTF-8 bytes)'), 'password');
			content.appendChild(E('h3', {}, _('Change temporary password')));
			content.appendChild(password.node);
			content.appendChild(button(_('Update password'), function() {
				if (utf8ByteLength(password.input.value) < 12 ||
					new TextEncoder().encode(password.input.value).length > 128) {
					message(_('Password must be 12–128 UTF-8 bytes.'), true);
					return;
				}
				return changePasswordRPC(token, password.input.value).then(checked).then(function() {
					password.input.value = '';
					message(_('Password changed.'));
					return renderHome();
				}).catch(function(err) { message(err.message || _('Password change failed'), true); });
			}));
			content.appendChild(button(_('Cancel and sign out'), signOut, 'cbi-button'));
		}

		function addNavigation() {
			content.appendChild(E('div', { 'class': 'right' }, [
				button(_('Accounts'), loadAccounts, 'cbi-button'),
				button(_('Closure requests'), loadClosures, 'cbi-button'),
				button(_('Security audit'), loadAudit, 'cbi-button'),
				button(_('Sign out'), signOut, 'cbi-button-negative')
			]));
		}

		function renderHome() {
			if (!token) return renderLogin();
			message(_('Checking administrator privileges…'));
			return identityRPC(token).then(checked).then(function(result) {
				identity = result;
				content.replaceChildren();
				content.appendChild(E('h3', {}, _('CloudGate administration')));
				content.appendChild(E('p', {}, _('Signed in as %s (%s).').format(result.account_id || '', result.role || '')));
				content.appendChild(E('p', {}, _('All privileged actions are independently authorized by the backend.')));
				addNavigation();
				return loadAccounts();
			}).catch(function(err) {
				message(err.message || _('Unable to verify administrator privileges'), true);
				signOut();
			});
		}

		function loadAccounts() {
			if (!token) return renderLogin();
			message(_('Loading accounts…'));
			return accountsRPC(token, 100, 0).then(checked).then(function(result) {
				content.replaceChildren();
				content.appendChild(E('h3', {}, _('Account management')));
				content.appendChild(E('p', {}, _('Quota 0 means storage is disabled. Password reset revokes existing sessions and can require a new password at next sign-in.')));
				addNavigation();
				var table = E('table', { 'class': 'table' }, [ E('tr', { 'class': 'tr table-titles' }, [
					E('th', { 'class': 'th' }, _('Phone')),
					E('th', { 'class': 'th' }, _('Status / role')),
					E('th', { 'class': 'th' }, _('Used / quota (bytes)')),
					E('th', { 'class': 'th' }, _('Actions'))
				]) ]);
				(result.accounts || []).forEach(function(account) {
					var quota = E('input', { 'type': 'number', 'min': '0', 'step': '1', 'value': String(account.quota_bytes || 0), 'class': 'cbi-input-text' });
					var newPassword = E('input', { 'type': 'password', 'placeholder': _('New password (12–128 bytes)'), 'class': 'cbi-input-text' });
					var actions = E('div', {}, [
						quota,
						button(_('Save quota'), function() {
							var value = Number(quota.value);
							if (!Number.isSafeInteger(value) || value < 0) { message(_('Enter a valid non-negative quota.'), true); return; }
							return quotaRPC(token, account.id, value).then(checked).then(function() { message(_('Quota updated.')); return loadAccounts(); })
								.catch(function(err) { message(err.message || _('Quota update failed'), true); });
						}, 'cbi-button'),
						newPassword,
						button(_('Reset password'), function() {
							var bytes = utf8ByteLength(newPassword.value);
							if (bytes < 12 || bytes > 128) { message(_('Password must be 12–128 UTF-8 bytes.'), true); return; }
							return resetRPC(token, account.id, newPassword.value, true).then(checked).then(function() {
								newPassword.value = '';
								message(_('Password reset; the user must change it at next sign-in.'));
							}).catch(function(err) { message(err.message || _('Password reset failed'), true); });
						}, 'cbi-button')
					]);
					if (identity && identity.role === 'superadmin' && account.id !== identity.account_id) {
						if (account.role !== 'admin' && account.role !== 'superadmin') actions.appendChild(button(_('Grant admin'), function() {
							if (!confirm(_('Grant administrator privileges to this account?'))) return;
							return roleRPC(token, account.id, 'admin').then(checked).then(loadAccounts)
								.catch(function(err) { message(err.message || _('Role update failed'), true); });
						}, 'cbi-button'));
						if (account.role !== 'superadmin') actions.appendChild(button(_('Grant superadmin'), function() {
							if (!confirm(_('Grant superadmin privileges? This grants access to sensitive administration functions.'))) return;
							return roleRPC(token, account.id, 'superadmin').then(checked).then(loadAccounts)
								.catch(function(err) { message(err.message || _('Role update failed'), true); });
						}, 'cbi-button'));
					}
					if (identity && identity.role === 'superadmin' && account.id !== identity.account_id &&
						(account.role === 'admin' || account.role === 'superadmin')) {
						actions.appendChild(button(_('Revoke administrator role'), function() {
							if (!confirm(_('Remove administrator privileges from this account? The account will remain active as a normal user.'))) return;
							return roleRPC(token, account.id, 'user').then(checked).then(loadAccounts)
								.catch(function(err) { message(err.message || _('Role revocation failed'), true); });
						}, 'cbi-button-negative'));
					}
					if (identity && identity.role === 'superadmin') {
						actions.appendChild(button(_('Reveal password'), function() {
							if (!confirm(_('Reveal this account’s currently stored password copy? This action is audited.'))) return;
							return revealRPC(token, account.id).then(checked).then(function(result) {
								if (typeof result.password !== 'string') throw new Error(_('Password is unavailable'));
								alert(_('Password for %s:').format(account.phone || account.id) + '\n\n' + result.password);
								result.password = '';
						}).catch(function(err) { message(err.message || _('Password reveal denied'), true); });
					}, 'cbi-button'));
					}
					table.appendChild(E('tr', { 'class': 'tr' }, [
						E('td', { 'class': 'td' }, account.phone || ''),
						E('td', { 'class': 'td' }, (account.status || '') + ' / ' + (account.role || _('user'))),
						E('td', { 'class': 'td' }, String(account.used_bytes || 0) + ' / ' + String(account.quota_bytes || 0)),
						E('td', { 'class': 'td' }, actions)
					]));
				});
				content.appendChild(table);
				message(_('Account list loaded.'));
			}).catch(function(err) {
				message(err.message || _('Unable to load accounts'), true);
				if (/401|403|denied|unauthorized/i.test(err.message || '')) signOut();
			});
		}

		function loadClosures() {
			if (!token) return renderLogin();
			message(_('Loading closure requests…'));
			return closuresRPC(token).then(checked).then(function(result) {
				content.replaceChildren();
				content.appendChild(E('h3', {}, _('Account closure review')));
				content.appendChild(E('p', {}, _('Pending requests do not disable accounts or delete data. Approval disables sign-in and revokes sessions; account data remains retained. Rejections are retained as review records.')));
				addNavigation();
				var table = E('table', { 'class': 'table' }, [ E('tr', { 'class': 'tr table-titles' }, [
					E('th', { 'class': 'th' }, _('Request')),
					E('th', { 'class': 'th' }, _('Phone / account')),
					E('th', { 'class': 'th' }, _('Requested (UTC)')),
					E('th', { 'class': 'th' }, _('Status')),
					E('th', { 'class': 'th' }, _('Actions'))
				]) ]);
				(result.requests || []).forEach(function(item) {
					var actions = E('div', {}, []);
					if (item.status === 'pending') {
						actions.appendChild(button(_('Approve'), function() {
							if (!confirm(_('Approve this request? The account will be disabled and its sessions revoked; data will be retained.'))) return;
							return reviewClosureRPC(token, item.id, 'approve').then(checked).then(loadClosures).catch(function(err) { message(err.message || _('Review failed'), true); });
						}, 'cbi-button-action'));
						actions.appendChild(button(_('Reject'), function() {
							if (!confirm(_('Reject this request?'))) return;
							return reviewClosureRPC(token, item.id, 'reject').then(checked).then(loadClosures).catch(function(err) { message(err.message || _('Review failed'), true); });
						}, 'cbi-button'));
					}
					table.appendChild(E('tr', { 'class': 'tr' }, [
						E('td', { 'class': 'td' }, item.id || ''),
						E('td', { 'class': 'td' }, (item.phone || '') + ' / ' + (item.account_id || '')),
						E('td', { 'class': 'td' }, item.requested_at || ''),
						E('td', { 'class': 'td' }, item.status || ''),
						E('td', { 'class': 'td' }, actions)
					]));
				});
				content.appendChild(table);
				message(_('Closure requests loaded.'));
			}).catch(function(err) { message(err.message || _('Unable to load closure requests'), true); });
		}

		function loadAudit() {
			if (!token) return renderLogin();
			message(_('Loading security audit…'));
			return auditRPC(token, 100, 0).then(checked).then(function(result) {
				content.replaceChildren();
				content.appendChild(E('h3', {}, _('Security audit log')));
				addNavigation();
				var table = E('table', { 'class': 'table' }, [ E('tr', { 'class': 'tr table-titles' }, [
					E('th', { 'class': 'th' }, _('Time (UTC)')),
					E('th', { 'class': 'th' }, _('Action')),
					E('th', { 'class': 'th' }, _('Actor')),
					E('th', { 'class': 'th' }, _('Subject')),
					E('th', { 'class': 'th' }, _('Details'))
				]) ]);
				(result.events || []).forEach(function(event) {
					var details = '';
					try { details = JSON.stringify(event.details || {}); } catch (e) { details = ''; }
					table.appendChild(E('tr', { 'class': 'tr' }, [
						E('td', { 'class': 'td' }, event.created_at || ''),
						E('td', { 'class': 'td' }, event.action || ''),
						E('td', { 'class': 'td' }, event.actor_id || ''),
						E('td', { 'class': 'td' }, event.subject_id || ''),
						E('td', { 'class': 'td' }, details)
					]));
				});
				content.appendChild(table);
				message(_('Audit events loaded.'));
			}).catch(function(err) { message(err.message || _('Unable to load audit events'), true); });
		}

		root.appendChild(E('h2', {}, _('CloudGate administration')));
		root.appendChild(notice);
		root.appendChild(content);
		if (location.protocol !== 'https:') message(_('HTTPS is required before administrator credentials can be submitted.'), true);
		renderLogin();
		return root;
	}
});
