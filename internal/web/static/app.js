// Start of the Web UI. The pages call the JSON API; the login cookie is sent by the browser, so no token is stored here.
import { $, $$, api, fail, initTabs, page, run } from './common.js';

const pages = {
	login: () => import('./login.js'),
	user: () => import('./user.js'),
	edit: () => import('./edit.js'),
	preview: () => import('./preview.js'),
	admin: () => import('./admin.js'),
};

// showUpdate tells an admin that a newer release exists.
async function showUpdate() {
	const version = await api('GET', '/version');
	if (!version.update_available) return;
	$('#update-version').textContent = version.latest;
	// Not releases/latest: that is a release of the PHP version.
	$('#update-link').href = `https://github.com/KIMB-technologies/Radio-API/releases/tag/${encodeURIComponent(version.latest)}`;
	$('#update').hidden = false;
}

async function init() {
	$$('[data-close]').forEach((node) => node.addEventListener('click', () => node.closest('dialog').close()));
	const { init: initPage } = await pages[page]();
	if (page === 'login') {
		initPage();
		return;
	}
	const me = await api('GET', '/me');
	$$('[data-auth]').forEach((node) => { node.hidden = false; });
	$('#logout').addEventListener('click', run(async () => {
		await api('POST', '/logout');
		location.assign('/app/login');
	}));
	if (me.is_admin) {
		$$('[data-admin]').forEach((node) => { node.hidden = false; });
		showUpdate().catch(fail);
	}
	initTabs();
	await initPage(me);
}

init().catch(fail);
