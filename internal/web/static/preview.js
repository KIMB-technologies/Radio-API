// Preview page. It follows the radio views of the JSON API, as the legacy viewer follows the Radio-API. A view is
// a list of entries: a directory or podcast opens the next list, a station or episode plays. Only the radio
// views and the finished route are called. A view URL from the server is followed as it is; errors keep the
// list on screen, so "up" still works.
import { $, $$, api, button, el, fail, radioId, run, t } from './common.js';

let current = '';
let previous = '';

const getView = (url) => api('GET', url.replace(/^\/api/, ''));

// playView asks the server for the stream of a station or episode (this also records the play) and starts it.
// The view is returned once the server answered: a stream that cannot play must not undo the server's state.
async function playView(url) {
	const view = await getView(url);
	const audio = $('#audio');
	$('#now-name').textContent = view.name ?? view.episode_name;
	// The logo shows once it is loaded, so neither a broken one nor the one of the last play is seen.
	$('#now-logo').hidden = true;
	$('#now-logo').src = view.logo;
	$('#player').hidden = false;
	audio.src = view.stream;
	audio.play().catch(fail);
	return view;
}

// episodeRow shows an episode of a podcast with its finished mark.
function episodeRow(entry) {
	// The episode ID is podcast ID X episode number; the finished route takes the podcast ID and the number.
	const [podcastId, n] = entry.id.split('X');
	const done = el('input', { type: 'checkbox', 'data-episode': entry.id });
	done.checked = !entry.unread;
	done.addEventListener('change', run(async () => {
		done.disabled = true;
		try {
			await api('PUT', `/radios/${radioId}/items/${podcastId}/episodes/${n}/finished`, { finished: done.checked });
		} catch (err) {
			done.checked = !done.checked;
			throw err;
		} finally {
			done.disabled = false;
		}
		// Unread episodes come first, so the episode has another place now. The player is not part of the list and plays on.
		await showView(current);
		$(`[data-episode="${entry.id}"]`)?.focus({ preventScroll: true });
	}));
	// Playing starts the episode, so the server reports it read now; the mark follows the answer. The list is not
	// loaded again here: showing it sets an episode started within the last two minutes back to unread.
	const play = button(entry.name, async () => {
		const view = await playView(entry.url);
		done.checked = !view.unread;
	});
	return el('li', {}, play, el('label', { class: 'check' }, done, el('span', { text: t('edit.finished') })));
}

// markAll sets the finished mark of all episodes of the podcast on screen, one call per episode that changes.
async function markAll(finished) {
	const url = current;
	const boxes = [...$$('[data-episode]')];
	let pending = boxes.filter((box) => box.checked !== finished);
	// An episode started within the last two minutes shows as finished, but goes back to unread when the list is
	// shown again. Any call for the podcast makes the marks final, so one is sent even if none has to change.
	if (pending.length === 0) pending = boxes.slice(0, 1);
	const buttons = $$('#mark-all button');
	buttons.forEach((b) => { b.disabled = true; });
	try {
		for (const box of pending) {
			const [podcastId, n] = box.dataset.episode.split('X');
			await api('PUT', `/radios/${radioId}/items/${podcastId}/episodes/${n}/finished`, { finished });
			// Set one by one, so the marks are right if a later call fails.
			box.checked = finished;
		}
	} finally {
		buttons.forEach((b) => { b.disabled = false; });
	}
	// The user may have opened another list in the meantime.
	if (current === url) await showView(url);
}

// entryRow shows one entry of a view.
function entryRow(entry) {
	// An own stream that is not live is an episode with the ID of its stream alone (1 to 999): it has no finished
	// mark, it just plays.
	if (entry.type === 'episode' && /^[0-9]+X[0-9]+$/.test(entry.id)) return episodeRow(entry);
	if (entry.type === 'station' || entry.type === 'episode') return el('li', {}, button(entry.name, () => playView(entry.url)));
	return el('li', {}, button(`${entry.name} →`, () => showView(entry.url)));
}

// showView loads a view (the URL of the server) into the list.
async function showView(url) {
	const view = await getView(url);
	current = url;
	previous = view.previous;
	$('#up').hidden = previous === '';
	$('#entries').replaceChildren(...view.items.map(entryRow));
	$('#entries-empty').hidden = view.items.length > 0;
	$('#mark-all').hidden = $('[data-episode]') === null;
}

export function init() {
	$('#now-logo').addEventListener('load', () => { $('#now-logo').hidden = false; });
	$('#up').addEventListener('click', run(() => previous && showView(previous)));
	$('#mark-heard').addEventListener('click', run(() => markAll(true)));
	$('#mark-unheard').addEventListener('click', run(() => markAll(false)));
	return showView(`/api/radios/${radioId}/radio`);
}
