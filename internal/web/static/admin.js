// Admin page: users, radios, import and export, and the server itself.
import { $, api, ask, button, closeWith, el, formatTime, importSummary, loadTokens, onSubmit, openDialog, run, show, t, tell, warningList } from './common.js';

let users = [];
// What the open dialogs work on: an existing user or radio, or null for a new one.
let editedUser = null;
let editedRadio = null;

const userName = (id) => users.find((u) => u.id === id)?.username ?? `${t('label.id')} ${id}`;

// load shows the users and the radios, whose list names the users.
async function load() {
	const [userList, radios] = await Promise.all([api('GET', '/admin/users'), api('GET', '/admin/radios')]);
	users = userList;
	$('#users tbody').replaceChildren(...users.map(userRow));
	$('#admin-radios tbody').replaceChildren(...radios.map(radioRow));
}

// Users

function userRow(u) {
	return el('tr', {},
		el('td', { text: u.id }),
		el('td', { text: u.username }),
		el('td', { text: u.is_admin ? t('common.yes') : t('common.no') }),
		el('td', {}, el('div', { class: 'buttons' },
			button(t('button.edit'), () => openUser(u)),
			button(t('button.logins'), () => openTokens(u)),
			button(t('button.delete'), () => deleteUser(u)))));
}

function openUser(u) {
	const form = $('#user-form');
	editedUser = u;
	form.reset();
	form.elements.username.value = u?.username ?? '';
	form.elements.password.required = !u;
	form.elements.is_admin.checked = u?.is_admin ?? false;
	$('#user-title').textContent = u ? t('admin.user.edit') : t('admin.user.create');
	$('#password-hint').hidden = !u;
	openDialog($('#user-dialog'));
}

async function saveUser(fields) {
	const body = { username: fields.username.value, is_admin: fields.is_admin.checked };
	if (fields.password.value) body.password = fields.password.value;
	if (editedUser) await api('PUT', `/admin/users/${editedUser.id}`, body);
	else await api('POST', '/admin/users', body);
	closeWith($('#user-dialog'), t('admin.user.saved'));
	await load();
}

async function deleteUser(u) {
	if (!await ask(t('admin.user.confirm', { name: u.username }), t('button.delete'))) return;
	await api('DELETE', `/admin/users/${u.id}`);
	show(t('admin.user.deleted'), false);
	await load();
}

async function openTokens(u) {
	const count = await loadTokens(u.id);
	$('#tokens-title').textContent = t('tokens.of', { name: u.username });
	$('#tokens-empty').hidden = count > 0;
	openDialog($('#tokens-dialog'));
}

// Radios

function radioRow(r) {
	return el('tr', {},
		el('td', { text: r.id }),
		el('td', { text: r.user_id ? userName(r.user_id) : '-' }),
		el('td', { class: 'long', text: r.mac ?? '' }),
		el('td', { class: 'long', text: r.r_id ?? '' }),
		el('td', { text: r.code }),
		el('td', { text: formatTime(r.last_seen) }),
		el('td', {}, el('div', { class: 'buttons' },
			button(t('button.edit'), () => openRadio(r)),
			el('a', { class: 'button', href: `/app/radios/${r.id}/edit`, text: t('admin.radio.items') }),
			el('a', { class: 'button', href: `/app/radios/${r.id}/preview`, text: t('button.preview') }),
			button(t('button.delete'), () => deleteRadio(r)))));
}

function openRadio(r) {
	const form = $('#radio-form');
	editedRadio = r;
	form.reset();
	form.elements.mac.value = r?.mac ?? '';
	form.elements.r_id.value = r?.r_id ?? '';
	form.elements.user_id.replaceChildren(
		el('option', { value: '', text: t('admin.radio.no_user') }),
		...users.map((u) => el('option', { value: u.id, text: u.username })));
	form.elements.user_id.value = r?.user_id ?? '';
	$('#radio-title').textContent = r ? t('admin.radio.edit') : t('admin.radio.create');
	openDialog($('#radio-dialog'));
}

async function saveRadio(fields) {
	const userId = fields.user_id.value;
	const body = {
		// An XML radio has a MAC, a JSON radio an R-ID; an empty field is sent as null.
		mac: fields.mac.value.trim() || null,
		r_id: fields.r_id.value.trim() || null,
		user_id: userId ? Number(userId) : null,
	};
	if (editedRadio) await api('PUT', `/admin/radios/${editedRadio.id}`, body);
	else await api('POST', '/admin/radios', body);
	closeWith($('#radio-dialog'), t('admin.radio.saved'));
	await load();
}

async function deleteRadio(r) {
	if (!await ask(t('admin.radio.confirm', { code: r.code }), t('button.delete'))) return;
	await api('DELETE', `/radios/${r.id}`);
	show(t('admin.radio.deleted'), false);
	await load();
}

// Import

async function importDump(fields) {
	if (!await ask(t('admin.import.confirm'), t('admin.import.button'))) return;
	await api('POST', '/admin/import', await fields.file.files[0].text());
	await tell(t('admin.import.done'));
	location.assign('/app/login');
}

async function importLegacy(fields) {
	if (!await ask(t('admin.legacy.confirm'), t('button.import'))) return;
	const result = await api('POST', '/admin/import-legacy', await fields.file.files[0].text());
	const box = $('#legacy-result');
	box.replaceChildren(
		el('p', { text: t('admin.legacy.result', { count: result.radios.length, skipped: result.skipped.length }) }),
		...result.radios.map(legacyRadio),
		...warningList(result.warnings));
	box.hidden = false;
	$('#legacy-form').reset();
	show(t('import.done'), false);
	await load();
}

// legacyRadio shows one radio of a legacy import: the code to claim it with, and what came with it.
function legacyRadio(radio) {
	const notes = [importSummary(radio.imported)];
	if (radio.code_changed) notes.push(t('admin.legacy.new_code'));
	if (radio.replaced > 0) notes.push(t('admin.legacy.replaced'));
	return el('div', {},
		el('p', {}, el('strong', { text: `${t('label.code')} ${radio.code}` }), ' ', notes.join(' ')),
		...warningList(radio.imported.warnings));
}

// More

const facts = (list) => list.flatMap(([name, value]) => [el('dt', { text: name }), el('dd', { text: value })]);

async function loadVersion() {
	const version = await api('GET', '/version');
	$('#version').replaceChildren(...facts([
		[t('admin.version.current'), version.version + (version.development ? ` (${t('admin.version.development')})` : '')],
		[t('admin.version.build'), t(`build.${version.build}`)],
		[t('admin.version.update'), version.update_available ? `${t('update.available')} ${version.latest ?? ''}` : t('admin.version.none')],
		[t('admin.version.checked'), version.checked ? formatTime(version.checked) : t('admin.version.never')],
	]));
}

async function loadHealth() {
	// A failed check is answered with 503 and the same body.
	const health = await api('GET', '/healthz').catch((err) => {
		if (err.data?.checks) return err.data;
		throw err;
	});
	const names = {
		database: t('admin.health.database'),
		image_cache: t('admin.images'),
		image_conversion: t('admin.health.image_conversion'),
	};
	$('#health').replaceChildren(...facts(Object.entries(health.checks).map(([name, state]) => [
		names[name] ?? name,
		state === 'ok' ? t('admin.health.ok') : t('admin.health.error'),
	])));
}

async function clearImages() {
	if (!await ask(t('admin.images.confirm'), t('button.clear_images'))) return;
	const res = await api('DELETE', '/admin/image-cache');
	show(t('admin.images.done', { count: res.removed }), false);
}

export function init(me) {
	if (!me.is_admin) {
		$('#forbidden').hidden = false;
		return null;
	}
	$('#admin').hidden = false;
	$('#new-user').addEventListener('click', () => openUser(null));
	$('#new-radio').addEventListener('click', () => openRadio(null));
	onSubmit($('#user-form'), saveUser);
	onSubmit($('#radio-form'), saveRadio);
	onSubmit($('#import-form'), importDump);
	onSubmit($('#legacy-form'), importLegacy);
	$('#clear-images')?.addEventListener('click', run(clearImages));
	return Promise.all([load(), loadVersion(), loadHealth()]);
}
