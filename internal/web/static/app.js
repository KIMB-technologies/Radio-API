// Web UI. The pages call the JSON API; the login cookie is sent by the browser, so no token is stored here.
(() => {
	'use strict';

	const I18N = JSON.parse(document.getElementById('i18n').textContent);
	const page = document.body.dataset.page;
	const $ = (selector) => document.querySelector(selector);
	const t = (key) => I18N[key] || key;

	// el creates an element. Attributes named on... become event listeners and "text" sets the text.
	function el(tag, attrs, ...children) {
		const node = document.createElement(tag);
		for (const [name, value] of Object.entries(attrs || {})) {
			if (name === 'text') node.textContent = value;
			else if (name.startsWith('on')) node.addEventListener(name.slice(2), value);
			else node.setAttribute(name, value);
		}
		node.append(...children);
		return node;
	}

	function show(message, isError) {
		const box = $('#message');
		box.textContent = message;
		box.className = isError ? 'error' : 'ok';
		box.hidden = !message;
	}

	function fail(err) {
		show(err.message || t('common.error'), true);
	}

	// api calls the JSON API. A 401 on a page other than the login page sends the user to the login page.
	async function api(method, path, body) {
		const init = { method, credentials: 'same-origin', headers: {} };
		if (body !== undefined) {
			init.headers['Content-Type'] = 'application/json';
			init.body = typeof body === 'string' ? body : JSON.stringify(body);
		}
		const res = await fetch('/api' + path, init);
		if (res.status === 204) return null;
		const data = await res.json().catch(() => ({}));
		if (!res.ok) {
			if (res.status === 401 && page !== 'login') location.assign('/app/login');
			throw new Error(data.error || res.statusText);
		}
		return data;
	}

	async function logout() {
		try {
			await api('POST', '/logout');
		} catch (err) {
			fail(err);
			return;
		}
		location.assign('/app/login');
	}

	function initLogin() {
		const credentials = (form) => {
			const f = new FormData(form);
			return { username: f.get('username'), password: f.get('password') };
		};
		$('#login-form').addEventListener('submit', async (e) => {
			e.preventDefault();
			try {
				await api('POST', '/login', credentials(e.target));
				location.assign('/app/');
			} catch (err) {
				fail(err);
			}
		});
		const register = $('#register-form');
		if (register) {
			register.addEventListener('submit', async (e) => {
				e.preventDefault();
				try {
					await api('POST', '/register', credentials(e.target));
					await api('POST', '/login', credentials(e.target));
					location.assign('/app/');
				} catch (err) {
					fail(err);
				}
			});
		}
	}

	// User page

	async function loadRadios() {
		const radios = await api('GET', '/radios');
		$('#radios tbody').replaceChildren(...radios.map((r) => el('tr', {},
			el('td', { text: r.code }),
			el('td', { text: r.mac ?? '' }),
			el('td', { text: r.r_id ?? '' }),
			el('td', {},
				el('a', { class: 'button', href: `/app/radios/${r.id}/preview`, text: t('button.preview') })))));
		$('#radios').hidden = radios.length === 0;
		$('#radios-empty').hidden = radios.length > 0;
	}

	function initUser() {
		$('#claim-form').addEventListener('submit', async (e) => {
			e.preventDefault();
			const code = new FormData(e.target).get('code').trim();
			try {
				await api('POST', '/radios/claim', { code });
				e.target.reset();
				show(t('user.claimed'), false);
				await loadRadios();
			} catch (err) {
				fail(err);
			}
		});
		return loadRadios();
	}

	// Preview page

	// episodeRow shows one podcast episode with its audio and its finished flag.
	function episodeRow(radioId, item, ep) {
		const path = `/radios/${radioId}/items/${item.id}/episodes/${ep.id}`;
		const done = el('input', { type: 'checkbox' });
		done.checked = ep.finished;
		done.addEventListener('change', async () => {
			try {
				await api('PUT', `${path}/finished`, { finished: done.checked });
			} catch (err) {
				done.checked = !done.checked;
				fail(err);
			}
		});
		return el('li', { class: 'episode' },
			el('strong', { text: ep.title }),
			el('audio', { controls: '', preload: 'none', src: `/api${path}/play` }),
			el('label', { class: 'check' }, done, el('span', { text: t('preview.finished') })));
	}

	// showEpisodes loads the episodes of a podcast into its panel.
	async function showEpisodes(radioId, item, panel) {
		const data = await api('GET', `/radios/${radioId}/items/${item.id}/episodes`);
		panel.replaceChildren(
			el('h3', { text: data.title || item.name }),
			el('ol', { class: 'episodes' }, ...data.episodes.map((ep) => episodeRow(radioId, item, ep))));
	}

	function itemRow(radioId, item) {
		const path = `/radios/${radioId}/items/${item.id}`;
		const kind = el('span', { class: 'hint', text: t(item.kind === 'podcast' ? 'preview.podcast' : 'preview.station') });
		if (item.kind === 'podcast') {
			const panel = el('div');
			const button = el('button', { type: 'button', text: t('preview.episodes'), onclick: async () => {
				try {
					await showEpisodes(radioId, item, panel);
				} catch (err) {
					fail(err);
				}
			} });
			return el('li', {}, el('strong', { text: item.name }), ' ', kind, ' ', button, panel);
		}
		if (item.type === 'nc') {
			return el('li', {}, el('strong', { text: item.name }), ' ', kind, el('p', { class: 'hint', text: t('preview.nc_note') }));
		}
		return el('li', {}, el('strong', { text: item.name }), ' ', kind,
			el('audio', { controls: '', preload: 'none', src: `/api${path}/play` }));
	}

	async function initPreview() {
		const radioId = document.body.dataset.radioId;
		const items = await api('GET', `/radios/${radioId}/items`);
		$('#items').replaceChildren(...items.map((item) => itemRow(radioId, item)));
		$('#items-empty').hidden = items.length > 0;
	}

	// Admin page

	function resetUserForm() {
		const form = $('#user-form');
		form.reset();
		form.elements.id.value = '';
		form.elements.password.required = true;
		$('#user-form-title').textContent = t('admin.user.create');
		$('#password-hint').hidden = true;
	}

	function editUser(u) {
		const form = $('#user-form');
		form.elements.id.value = u.id;
		form.elements.username.value = u.username;
		form.elements.password.value = '';
		form.elements.password.required = false;
		form.elements.is_admin.checked = u.is_admin;
		$('#user-form-title').textContent = t('admin.user.edit');
		$('#password-hint').hidden = false;
	}

	async function deleteUser(u) {
		if (!confirm(t('admin.user.confirm'))) return;
		try {
			await api('DELETE', `/admin/users/${u.id}`);
			show(t('admin.user.deleted'), false);
			await Promise.all([loadUsers(), loadAdminRadios()]);
		} catch (err) {
			fail(err);
		}
	}

	async function loadUsers() {
		const users = await api('GET', '/admin/users');
		$('#users tbody').replaceChildren(...users.map((u) => el('tr', {},
			el('td', { text: u.id }),
			el('td', { text: u.username }),
			el('td', { text: u.is_admin ? t('common.yes') : t('common.no') }),
			el('td', {},
				el('button', { type: 'button', text: t('button.edit'), onclick: () => editUser(u) }),
				el('button', { type: 'button', text: t('button.delete'), onclick: () => deleteUser(u) })))));
	}

	async function saveUser(e) {
		e.preventDefault();
		const form = e.target;
		const body = { username: form.elements.username.value, is_admin: form.elements.is_admin.checked };
		if (form.elements.password.value) body.password = form.elements.password.value;
		const id = form.elements.id.value;
		try {
			if (id) await api('PUT', `/admin/users/${id}`, body);
			else await api('POST', '/admin/users', body);
			resetUserForm();
			show(t('admin.user.saved'), false);
			await loadUsers();
		} catch (err) {
			fail(err);
		}
	}

	function resetRadioForm() {
		const form = $('#radio-form');
		form.reset();
		form.elements.id.value = '';
		$('#radio-form-title').textContent = t('admin.radio.create');
	}

	function editRadio(r) {
		const form = $('#radio-form');
		form.elements.id.value = r.id;
		form.elements.mac.value = r.mac ?? '';
		form.elements.r_id.value = r.r_id ?? '';
		form.elements.user_id.value = r.user_id ?? '';
		form.elements.own_state.checked = r.own_state;
		$('#radio-form-title').textContent = t('admin.radio.edit');
	}

	async function deleteRadio(r) {
		if (!confirm(t('admin.radio.confirm'))) return;
		try {
			await api('DELETE', `/admin/radios/${r.id}`);
			show(t('admin.radio.deleted'), false);
			await loadAdminRadios();
		} catch (err) {
			fail(err);
		}
	}

	async function loadAdminRadios() {
		const radios = await api('GET', '/admin/radios');
		$('#admin-radios tbody').replaceChildren(...radios.map((r) => el('tr', {},
			el('td', { text: r.id }),
			el('td', { text: r.user_id ?? '-' }),
			el('td', { text: r.mac ?? '' }),
			el('td', { text: r.r_id ?? '' }),
			el('td', { text: r.code }),
			el('td', { text: r.own_state ? t('common.yes') : t('common.no') }),
			el('td', {},
				el('button', { type: 'button', text: t('button.edit'), onclick: () => editRadio(r) }),
				el('button', { type: 'button', text: t('button.delete'), onclick: () => deleteRadio(r) })))));
	}

	async function saveRadio(e) {
		e.preventDefault();
		const form = e.target;
		const userId = form.elements.user_id.value;
		const body = {
			mac: form.elements.mac.value,
			r_id: form.elements.r_id.value,
			user_id: userId ? Number(userId) : null,
			own_state: form.elements.own_state.checked,
		};
		const id = form.elements.id.value;
		try {
			if (id) await api('PUT', `/admin/radios/${id}`, body);
			else await api('POST', '/admin/radios', body);
			resetRadioForm();
			show(t('admin.radio.saved'), false);
			await loadAdminRadios();
		} catch (err) {
			fail(err);
		}
	}

	async function importDump(e) {
		e.preventDefault();
		const file = e.target.elements.file.files[0];
		if (!file || !confirm(t('admin.import.confirm'))) return;
		try {
			await api('POST', '/admin/import', await file.text());
			alert(t('admin.import.done'));
			location.assign('/app/login');
		} catch (err) {
			fail(err);
		}
	}

	function initAdmin() {
		$('#admin').hidden = false;
		$('#user-form').addEventListener('submit', saveUser);
		$('#user-reset').addEventListener('click', resetUserForm);
		$('#radio-form').addEventListener('submit', saveRadio);
		$('#radio-reset').addEventListener('click', resetRadioForm);
		$('#import-form').addEventListener('submit', importDump);
		return Promise.all([loadUsers(), loadAdminRadios()]);
	}

	// Start

	async function init() {
		if (page === 'login') {
			initLogin();
			return;
		}
		const me = await api('GET', '/me');
		document.querySelectorAll('[data-auth]').forEach((node) => { node.hidden = false; });
		$('#logout').addEventListener('click', logout);
		if (me.is_admin) {
			document.querySelectorAll('[data-admin]').forEach((node) => { node.hidden = false; });
		}
		if (page === 'user') {
			await initUser();
		} else if (page === 'preview') {
			await initPreview();
		} else if (page === 'admin') {
			if (me.is_admin) await initAdmin();
			else $('#forbidden').hidden = false;
		}
	}

	init().catch(fail);
})();
