// Helpers shared by the pages of the Web UI: texts, elements, JSON API calls, tabs and dialogs.

const I18N = JSON.parse(document.getElementById('i18n').textContent);

export const page = document.body.dataset.page;
export const radioId = document.body.dataset.radioId;
export const $ = (selector) => document.querySelector(selector);
export const $$ = (selector) => document.querySelectorAll(selector);

// t returns the text for key, with each {name} replaced by the value of that name.
export function t(key, values = {}) {
	return (I18N[key] || key).replace(/\{(\w+)\}/g, (match, name) => values[name] ?? match);
}

// el creates an element. Attributes named on... become event listeners and "text" sets the text.
export function el(tag, attrs, ...children) {
	const node = document.createElement(tag);
	for (const [name, value] of Object.entries(attrs || {})) {
		if (name === 'text') node.textContent = value;
		else if (name.startsWith('on')) node.addEventListener(name.slice(2), value);
		else node.setAttribute(name, value);
	}
	node.append(...children);
	return node;
}

// button creates a button whose action may be async; its errors are shown on the page.
export function button(text, action) {
	return el('button', { type: 'button', text, onclick: run(action) });
}

// show puts a message at the top of the page; an empty one hides it.
export function show(message, isError) {
	const box = $('#message');
	box.textContent = message;
	box.className = isError ? 'error' : 'ok';
	box.hidden = !message;
}

export function fail(err) {
	show(err.message || t('common.error'), true);
}

// run makes an event listener of an action that may be async: its errors are shown on the page.
export function run(action) {
	return async (e) => {
		try {
			await action(e);
		} catch (err) {
			fail(err);
		}
	};
}

// api calls the JSON API. A 401 on a page other than the login page sends the user to the login page.
// An error carries the answer of the server as data.
export async function api(method, path, body) {
	// The radio views translate their directory names by Accept-Language, so it carries the language of the page.
	const init = { method, credentials: 'same-origin', cache: 'no-store', headers: { 'Accept-Language': document.documentElement.lang } };
	if (body !== undefined) {
		init.headers['Content-Type'] = 'application/json';
		init.body = typeof body === 'string' ? body : JSON.stringify(body);
	}
	const res = await fetch('/api' + path, init);
	if (res.status === 204) return null;
	const data = await res.json().catch(() => ({}));
	if (!res.ok) {
		if (res.status === 401 && page !== 'login') location.assign('/app/login');
		throw Object.assign(new Error(data.error || res.statusText), { data });
	}
	return data;
}

// onSubmit runs an action when the form is sent. The submit button is off while it runs, so nothing is sent
// twice. An error is shown in the form if it has a place for it (the forms in dialogs), else on the page.
export function onSubmit(form, action) {
	const box = form.querySelector('.form-error');
	const submit = form.querySelector('[type="submit"]');
	form.addEventListener('submit', async (e) => {
		e.preventDefault();
		if (box) box.hidden = true;
		submit.disabled = true;
		try {
			await action(form.elements);
		} catch (err) {
			if (box) {
				box.textContent = err.message || t('common.error');
				box.hidden = false;
			} else {
				fail(err);
			}
		} finally {
			submit.disabled = false;
		}
	});
}

// openDialog opens a dialog of the page, without the error of its last use.
export function openDialog(dialog) {
	dialog.querySelectorAll('.form-error').forEach((box) => { box.hidden = true; });
	dialog.showModal();
}

// closeWith closes a dialog after its work is done and shows the message on the page.
export function closeWith(dialog, message) {
	dialog.close();
	show(message, false);
}

// askDialog shows a text with one or two buttons and resolves to true if the first one was pressed.
function askDialog(text, action, danger, cancel) {
	const dialog = $('#ask');
	$('#ask-text').textContent = text;
	$('#ask-ok').textContent = action;
	$('#ask-ok').className = danger ? 'danger' : 'primary';
	$('#ask-cancel').hidden = !cancel;
	dialog.returnValue = '';
	return new Promise((resolve) => {
		dialog.addEventListener('close', () => resolve(dialog.returnValue === 'ok'), { once: true });
		dialog.showModal();
		(cancel ? $('#ask-cancel') : $('#ask-ok')).focus();
	});
}

// ask asks before a change that cannot be undone. action is the text of the button that does it.
export const ask = (text, action) => askDialog(text, action, true, true);

// tell shows a text that has to be read before the page goes on.
export const tell = (text) => askDialog(text, t('button.ok'), false, false);

// initTabs shows the tab named in the address (#name), or the first one. The panel of #name has the ID tab-name.
export function initTabs() {
	const tabs = [...$$('[role="tab"]')];
	if (tabs.length === 0) return;
	const nameOf = (tab) => tab.hash.slice(1);
	const select = () => {
		const active = tabs.find((tab) => tab.hash === location.hash) ?? tabs[0];
		for (const tab of tabs) {
			const on = tab === active;
			tab.setAttribute('aria-selected', String(on));
			tab.tabIndex = on ? 0 : -1;
			$('#tab-' + nameOf(tab)).hidden = !on;
		}
		// The language links reload the page and keep its tab.
		$$('.langs a').forEach((link) => { link.hash = nameOf(active); });
	};
	tabs.forEach((tab, i) => {
		tab.id = 'tablink-' + nameOf(tab);
		tab.setAttribute('aria-controls', 'tab-' + nameOf(tab));
		$('#tab-' + nameOf(tab)).setAttribute('aria-labelledby', tab.id);
		tab.addEventListener('click', () => show('', false));
		tab.addEventListener('keydown', (e) => {
			const step = { ArrowRight: 1, ArrowLeft: -1, ' ': 0 }[e.key];
			if (step === undefined) return;
			e.preventDefault();
			const next = tabs[(i + step + tabs.length) % tabs.length];
			next.click();
			next.focus();
		});
	});
	window.addEventListener('hashchange', select);
	select();
}

const timeFormat = new Intl.DateTimeFormat(document.documentElement.lang, { dateStyle: 'medium', timeStyle: 'short' });

export const formatTime = (value) => timeFormat.format(new Date(value));

// loadTokens lists the logins of a user in the table #tokens, newest first, and returns their number.
export async function loadTokens(userId) {
	const tokens = await api('GET', `/users/${userId}/tokens`);
	tokens.sort((a, b) => b.created_at.localeCompare(a.created_at));
	$('#tokens tbody').replaceChildren(...tokens.map((token) => el('tr', {},
		el('td', { text: formatTime(token.created_at) }),
		el('td', { text: formatTime(token.expires_at) }))));
	return tokens.length;
}

// importSummary tells what was imported into a radio.
export function importSummary(result) {
	return t('import.result', {
		stations: result.stations + result.radio_browser_latest,
		podcasts: result.podcasts,
		categories: result.categories,
		episodes: result.finished_episodes,
	});
}

// warningList lists the entries an import skipped; without any it is empty.
export function warningList(warnings) {
	if (warnings.length === 0) return [];
	return [
		el('p', { text: t('import.warnings') }),
		el('ul', {}, ...warnings.map((text) => el('li', { text }))),
	];
}
