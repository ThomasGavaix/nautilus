// Jumping to a search result in a diagram: the host names the place as
// `naut logix graph --refs` does ("rung 19", "step S[1]"), and the element
// that draws it is scrolled into view and highlighted.

import type { SfcModel } from './sfc';

export type RevealMsg = { type: 'reveal'; kind: string; where: string; tag?: string };

/** The selector of the element that draws the place, or null when the
 * diagram has none. An SFC action has no box of its own: its step's. */
export function revealSelector(msg: RevealMsg, sfc: SfcModel | null): string | null {
	const name = msg.where.slice(msg.where.indexOf(' ') + 1);
	const q = (s: string) => s.replace(/["\\]/g, '\\$&');
	switch (msg.kind) {
		case 'rung':
			return `svg[data-kind="rung"][data-id="${q(name)}"]`;
		case 'step':
			return `g.step[data-id="${q('st:' + name)}"]`;
		case 'transition':
			return `[data-kind="transition"][data-id="${q('tr:' + name)}"]`;
		case 'action': {
			const step = sfc?.steps.find((s) => s.actions?.some((a) => a.target === name));
			return step ? `g.step[data-id="${q(step.id)}"]` : null;
		}
	}
	return null;
}

const FOUND = 'nx-found';
const FOUND_TAG = 'nx-found-tag';
/** How long the highlight stays: the blink of theme.css, then it is gone. */
const FLASH_MS = 1800;
let attempt = 0;

/** Find, scroll to and highlight. The diagram may still be drawing (a panel
 * just opened), so look again for a while; the last request wins. */
export function revealInDiagram(msg: RevealMsg, sfc: () => SfcModel | null): void {
	const mine = ++attempt;
	let tries = 0;
	const clear = () => {
		for (const e of document.querySelectorAll(`.${FOUND}, .${FOUND_TAG}`)) e.classList.remove(FOUND, FOUND_TAG);
	};
	const look = () => {
		if (mine !== attempt) return;
		const selector = revealSelector(msg, sfc());
		const found = selector ? document.querySelector(selector) : null;
		if (!found) {
			if (++tries < 40) setTimeout(look, 50);
			return;
		}
		// After the view's own first fit, which would scroll back to the top.
		setTimeout(() => {
			if (mine !== attempt) return;
			clear();
			const el = document.querySelector(selector!);
			if (!el) return;
			el.classList.add(FOUND);
			const tag = msg.tag?.toLowerCase();
			if (tag) {
				for (const x of el.querySelectorAll('[data-xref]')) {
					const name = (x.getAttribute('data-xref') ?? '').toLowerCase();
					if (name === tag || name.startsWith(tag + '.') || name.startsWith(tag + '[')) x.classList.add(FOUND_TAG);
				}
			}
			el.scrollIntoView({ block: 'center', inline: 'nearest' });
			setTimeout(() => {
				if (mine === attempt) clear();
			}, FLASH_MS);
		}, 200);
	};
	look();
}
