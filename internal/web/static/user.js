// Start page of a user: the radios and the account.
import { $, api, ask, button, el, formatTime, loadTokens, onSubmit, show, t } from './common.js';

// mask shows the first characters of a MAC or RID and hides the rest, so the list can be shown on screen.
const mask = (value) => (value ? value.slice(0, 4) + '***' : '');

// unclaimRadio releases a radio of the user. Its stations and podcasts stay with the radio.
async function unclaimRadio(radio) {
	if (!await ask(t('user.unclaim_confirm', { code: radio.code }), t('button.unclaim'))) return;
	await api('POST', `/radios/${radio.id}/unclaim`);
	show(t('user.unclaimed'), false);
	await loadRadios();
}

async function loadRadios() {
	const radios = await api('GET', '/radios');
	$('#radios tbody').replaceChildren(...radios.map((r) => el('tr', {},
		el('td', {}, el('strong', { text: r.code })),
		el('td', { text: mask(r.mac) }),
		el('td', { text: mask(r.r_id) }),
		el('td', { text: formatTime(r.last_seen) }),
		el('td', {}, el('div', { class: 'buttons' },
			el('a', { class: 'button', href: `/app/radios/${r.id}/edit`, text: t('button.edit') }),
			el('a', { class: 'button', href: `/app/radios/${r.id}/preview`, text: t('button.preview') }),
			button(t('button.unclaim'), () => unclaimRadio(r)))))));
	$('#radios').hidden = radios.length === 0;
	$('#radios-hint').hidden = radios.length === 0;
	$('#radios-empty').hidden = radios.length > 0;
}

export function init(me) {
	const claim = $('#claim-form');
	onSubmit(claim, async (fields) => {
		await api('POST', '/radios/claim', { code: fields.code.value.trim() });
		claim.reset();
		show(t('user.claimed'), false);
		await loadRadios();
	});

	const password = $('#password-form');
	onSubmit(password, async (fields) => {
		if (fields.new_password.value !== fields.repeat.value) throw new Error(t('user.password.mismatch'));
		await api('PUT', '/me/password', {
			current_password: fields.current_password.value,
			new_password: fields.new_password.value,
		});
		password.reset();
		show(t('user.password.changed'), false);
		await loadTokens(me.id);
	});
	return Promise.all([loadRadios(), loadTokens(me.id)]);
}
