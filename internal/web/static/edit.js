// Edit page of a radio: stations and podcasts, categories, and the radio itself (merge, allowed networks, export, import, unclaim, delete).
import { $, $$, api, ask, button, closeWith, el, importSummary, onSubmit, openDialog, radioId, run, show, t, warningList } from './common.js';

// The types a station or podcast can have, each with its name and what to enter as the address.
const typeNames = { radio: t('edit.type_radio'), rss: t('edit.type_rss'), nc: t('edit.type_nc') };
const urlHints = { radio: t('edit.url_radio'), rss: t('edit.url_rss'), nc: t('edit.url_nc') };
const itemTypes = { station: ['radio', 'nc'], podcast: ['rss', 'nc'] };

let categories = [];
let items = [];
// What the open dialogs work on: an existing entry, or null for a new one.
let editedItem = null;
let editedKind = 'station';
let editedCategory = null;

const badge = (text, className = '') => el('span', { class: 'badge ' + className, text });

// row is one line of a list: a name with badges, more lines of text, and buttons.
function row(name, badges, lines, buttons) {
	return el('li', {},
		el('div', { class: 'row-text' },
			el('div', {}, el('strong', { text: name }), ...badges.flatMap((node) => [' ', node])),
			...lines.filter(Boolean).map((text) => el('div', { class: 'hint clamp', text }))),
		el('div', { class: 'buttons' }, ...buttons));
}

// Lists

async function load() {
	[categories, items] = await Promise.all([
		api('GET', `/radios/${radioId}/categories`),
		api('GET', `/radios/${radioId}/items`),
	]);
	for (const [kind, id] of [['station', 'stations'], ['podcast', 'podcasts']]) {
		const list = items.filter((item) => item.kind === kind);
		$('#' + id).replaceChildren(...list.map(itemRow));
		$(`#${id}-empty`).hidden = list.length > 0;
	}
	$('#category-list').replaceChildren(...categories.map(categoryRow));
	$('#categories-empty').hidden = categories.length > 0;
}

// itemRow shows a station or podcast with the settings that have an effect: a Nextcloud station never uses its
// proxy flag, and a podcast streamed through the server never its final URL flag.
function itemRow(item) {
	const category = categories.find((c) => c.id === item.category_id);
	const badges = [badge(typeNames[item.type])];
	if (category) badges.unshift(badge((category.favorite ? '★ ' : '') + category.name, 'category'));
	if (item.proxy && !(item.kind === 'station' && item.type === 'nc')) badges.push(badge(t('edit.badge.proxy')));
	if (item.final_url && !item.proxy) badges.push(badge(t('edit.badge.final_url')));
	return row(item.name, badges, [item.url, item.kind === 'station' ? item.description : ''], [
		button(t('button.edit'), () => openItem(item.kind, item)),
		button(t('button.delete'), () => deleteItem(item)),
	]);
}

function categoryRow(category) {
	const count = items.filter((item) => item.category_id === category.id).length;
	const badges = category.favorite ? [badge('★ ' + t('edit.category.favorite'), 'category')] : [];
	return row(category.name, badges, [t('edit.category.count', { count })], [
		button(t('button.edit'), () => openCategory(category)),
		button(t('button.delete'), () => deleteCategory(category)),
	]);
}

async function deleteItem(item) {
	if (!await ask(t('edit.item.confirm', { name: item.name }), t('button.delete'))) return;
	await api('DELETE', `/radios/${radioId}/items/${item.id}`);
	show(t('edit.item.deleted'), false);
	await load();
}

async function deleteCategory(category) {
	if (!await ask(t('edit.category.confirm', { name: category.name }), t('button.delete'))) return;
	await api('DELETE', `/radios/${radioId}/categories/${category.id}`);
	show(t('edit.category.deleted'), false);
	await load();
}

// Dialog of a station or podcast

// fillCategories offers the categories of the radio and a new one, and chooses the one with the given ID.
function fillCategories(selected) {
	const select = $('#item-form').elements.category_id;
	select.replaceChildren(
		el('option', { value: '', text: t('edit.item.no_category') }),
		...categories.map((c) => el('option', { value: c.id, text: (c.favorite ? '★ ' : '') + c.name })),
		el('option', { value: 'new', text: t('edit.item.new_category') }));
	select.value = selected ?? '';
	updateItemForm();
}

// updateItemForm shows the fields and notes that fit the kind, the type, the category and the flags. A field that
// is not used is disabled; its stored value stays and is sent back on save.
function updateItemForm() {
	const fields = $('#item-form').elements;
	const podcast = editedKind === 'podcast';
	const ncStation = !podcast && fields.type.value === 'nc';
	const newCategory = fields.category_id.value === 'new';
	$$('#item-form [data-kind]').forEach((node) => { node.hidden = node.dataset.kind !== editedKind; });
	fields.description.disabled = podcast;
	fields.final_url.disabled = !podcast;
	fields.proxy.disabled = ncStation;
	fields.new_category.disabled = !newCategory;
	$('#new-category-field').hidden = !newCategory;
	$('#url-hint').textContent = urlHints[fields.type.value];
	$('#note-proxy').hidden = ncStation;
	$('#note-proxy-nc').hidden = !ncStation;
	$('#note-final-url').hidden = !podcast || fields.proxy.checked;
	$('#note-final-url-proxy').hidden = !podcast || !fields.proxy.checked;
}

// openItem opens the dialog for an item, or for a new one of the kind. values fills the fields of a new one.
function openItem(kind, item, values = {}) {
	const form = $('#item-form');
	const fields = form.elements;
	const from = item ?? values;
	editedKind = kind;
	editedItem = item;
	form.reset();
	fields.type.replaceChildren(...itemTypes[kind].map((type) => el('option', { value: type, text: typeNames[type] })));
	fields.type.value = from.type ?? itemTypes[kind][0];
	fields.name.value = from.name ?? '';
	fields.url.value = from.url ?? '';
	fields.description.value = from.description ?? '';
	fields.logo.value = from.logo ?? '';
	fields.proxy.checked = from.proxy ?? false;
	fields.final_url.checked = from.final_url ?? false;
	fillCategories(from.category_id);
	if (kind === 'podcast') $('#item-title').textContent = item ? t('edit.podcast.edit') : t('edit.podcast.create');
	else $('#item-title').textContent = item ? t('edit.station.edit') : t('edit.station.create');
	openDialog($('#item-dialog'));
	fields.name.focus();
}

async function saveItem(fields) {
	if (fields.category_id.value === 'new') {
		// The new category is chosen at once, so a second try after an error does not add it again.
		const created = await api('POST', `/radios/${radioId}/categories`, { name: fields.new_category.value.trim(), favorite: false });
		categories.push(created);
		fillCategories(created.id);
	}
	const category = fields.category_id.value;
	const body = {
		kind: editedKind,
		name: fields.name.value,
		url: fields.url.value,
		type: fields.type.value,
		description: fields.description.value,
		logo: fields.logo.value,
		proxy: fields.proxy.checked,
		final_url: editedKind === 'podcast' && fields.final_url.checked,
		category_id: category ? Number(category) : null,
	};
	if (editedItem) await api('PUT', `/radios/${radioId}/items/${editedItem.id}`, body);
	else await api('POST', `/radios/${radioId}/items`, body);
	closeWith($('#item-dialog'), t('edit.item.saved'));
	await load();
}

// Dialog of a category

function openCategory(category) {
	const form = $('#category-form');
	editedCategory = category;
	form.reset();
	form.elements.name.value = category?.name ?? '';
	form.elements.favorite.checked = category?.favorite ?? false;
	$('#category-title').textContent = category ? t('edit.category.edit') : t('edit.category.create');
	openDialog($('#category-dialog'));
}

async function saveCategory(fields) {
	const body = { name: fields.name.value.trim(), favorite: fields.favorite.checked };
	if (editedCategory) await api('PUT', `/radios/${radioId}/categories/${editedCategory.id}`, body);
	else await api('POST', `/radios/${radioId}/categories`, body);
	closeWith($('#category-dialog'), t('edit.category.saved'));
	await load();
}

// Radio-Browser dialog

// browserRow shows a Radio-Browser station. Choosing it opens the dialog of a new station with its values.
function browserRow(station) {
	return row(station.name, [], [station.description], [button(t('browser.use'), () => {
		$('#browser-dialog').close();
		openItem('station', null, {
			name: station.name.slice(0, 200),
			url: station.url,
			description: station.description.slice(0, 1000),
			logo: station.logo,
		});
	})]);
}

async function openBrowser() {
	const recent = await api('GET', `/radios/${radioId}/radio-browser-recent`);
	$('#last-streams').replaceChildren(...recent.map(browserRow));
	$('#last-empty').hidden = recent.length > 0;
	openDialog($('#browser-dialog'));
}

async function searchBrowser(fields) {
	const name = fields.name.value.trim();
	if (!name) return;
	const found = await api('GET', `/radio-browser/search?name=${encodeURIComponent(name)}`);
	$('#browser-none').hidden = found.length > 0;
	$('#browser-results').replaceChildren(...found.map(browserRow));
}

// Manage tab

async function importRadio(fields) {
	const mode = fields.mode.value;
	if (mode === 'replace' && !await ask(t('edit.import.confirm'), t('edit.import.replace_button'))) return;
	const result = await api('POST', `/radios/${radioId}/import?mode=${mode}`, await fields.file.files[0].text());
	const box = $('#radio-import-result');
	box.replaceChildren(el('p', { text: importSummary(result) }), ...warningList(result.warnings));
	box.hidden = false;
	$('#radio-import-form').reset();
	show(t('import.done'), false);
	await load();
}

async function unclaim() {
	if (!await ask(t('edit.unclaim.confirm'), t('button.unclaim'))) return;
	await api('POST', `/radios/${radioId}/unclaim`);
	location.assign('/app/');
}

async function deleteRadio() {
	if (!await ask(t('edit.delete.confirm'), t('edit.delete.heading'))) return;
	await api('DELETE', `/radios/${radioId}`);
	location.assign('/app/');
}

// initMerge shows the merge state of a radio and sets or removes its merge target. A change reloads the page,
// since a merged radio shows other content.
function initMerge(status) {
	if (status.target_id) {
		$('#merge-code').textContent = status.target_code ?? '';
		$('#merge-current').hidden = false;
		$('#unmerge').hidden = false;
	}
	onSubmit($('#merge-form'), async (fields) => {
		await api('PUT', `/radios/${radioId}/merge`, { target_code: fields.target_code.value.trim() });
		location.reload();
	});
	$('#unmerge').addEventListener('click', run(async () => {
		if (!await ask(t('edit.merge.unmerge_confirm'), t('button.unmerge'))) return;
		await api('DELETE', `/radios/${radioId}/merge`);
		location.reload();
	}));
}

// initNetwork shows the allowed networks of the radio and the IP address of the user, and saves them. An empty list
// removes the limit.
async function initNetwork() {
	onSubmit($('#network-form'), async (fields) => {
		const input = fields.allowed_domain;
		const list = input.value.trim();
		if (list) {
			const saved = await api('PUT', `/radios/${radioId}/allowed-domain`, { allowed_domain: list });
			input.value = saved.allowed_domain ?? '';
		} else {
			await api('DELETE', `/radios/${radioId}/allowed-domain`);
		}
		show(t(input.value.trim() ? 'edit.network.saved' : 'edit.network.removed'), false);
	});
	const [current, client] = await Promise.all([
		api('GET', `/radios/${radioId}/allowed-domain`),
		api('GET', '/me/ip'),
	]);
	$('#network-form').elements.allowed_domain.value = current.allowed_domain ?? '';
	if (client.ip) {
		$('#client-ip').textContent = client.ip;
		$('#network-ip').hidden = false;
		// The radios use IPv4, so an IPv6 address of the browser would lock them out.
		$('#network-ipv6').hidden = !client.ip.includes(':');
	}
}

export async function init() {
	const status = await api('GET', `/radios/${radioId}/merge`);
	initMerge(status);
	await initNetwork();
	$('#unclaim').addEventListener('click', run(unclaim));
	$('#delete-radio').addEventListener('click', run(deleteRadio));
	if (status.target_id) {
		// A merged radio shows the stations and podcasts of its target: this page only links there.
		$$('[data-merged-link]').forEach((link) => { link.href = `/app/radios/${status.target_id}/edit`; });
		$$('[data-merged]').forEach((node) => { node.hidden = false; });
		return;
	}
	$$('[data-own]').forEach((node) => { node.hidden = false; });

	$('#new-station').addEventListener('click', () => openItem('station', null));
	$('#new-podcast').addEventListener('click', () => openItem('podcast', null));
	$('#new-category').addEventListener('click', () => openCategory(null));
	$('#open-browser').addEventListener('click', run(openBrowser));
	const form = $('#item-form');
	for (const name of ['type', 'proxy', 'category_id']) form.elements[name].addEventListener('change', updateItemForm);
	onSubmit(form, saveItem);
	onSubmit($('#category-form'), saveCategory);
	onSubmit($('#browser-form'), searchBrowser);
	onSubmit($('#radio-import-form'), importRadio);
	await load();
}
