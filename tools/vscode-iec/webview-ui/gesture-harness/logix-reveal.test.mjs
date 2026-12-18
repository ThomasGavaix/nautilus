import { test } from 'node:test';
import assert from 'node:assert/strict';
import { recordClips, withPage, deliver, sleep } from './diagram-helpers.mjs';

// A search result: the diagram scrolls to the place and highlights it.

recordClips('logix-reveal');

const rungs = Array.from({ length: 40 }, (_, i) => ({
	name: String(i), line: i + 1, endLine: i + 1, pou: '',
	elements: [{ kind: 'contact', ref: i === 30 ? 'Wanted.DN' : 'Other' }],
	coils: [{ kind: 'coil', ref: 'Out' }]
}));
const steps = Array.from({ length: 14 }, (_, i) => ({
	id: `st:S[${i}]`, name: `S[${i}]`, initial: i === 0, line: 1, endLine: 1,
	actions: [{ qualifier: 'N', target: `A[${i}]`, line: 1 }]
}));
const trans = steps.slice(1).map((s, i) => ({
	id: `tr:T.${i}`, name: `T.${i}`, from: [`S[${i}]`], to: [s.name], cond: 'Go', kind: 'normal', line: 1, endLine: 1
}));

const state = (b, selector) =>
	b.eval(`(() => {
		const el = document.querySelector(${JSON.stringify(selector)});
		if (!el) return null;
		const r = el.getBoundingClientRect();
		return { found: el.classList.contains('nx-found'), visible: r.bottom > 0 && r.top < innerHeight, tags: el.querySelectorAll('.nx-found-tag').length, all: document.querySelectorAll('.nx-found').length };
	})()`);

test('reveal scrolls a ladder to the rung and marks the tag', async () => {
	await withPage(async (b) => {
		await deliver(b, { type: 'ldModel', model: { name: 'R', rungs }, title: 'R', readOnly: true });
		await deliver(b, { type: 'reveal', kind: 'rung', where: 'rung 30', tag: 'wanted' });
		await sleep(700);
		const s = await state(b, 'svg[data-kind="rung"][data-id="30"]');
		assert.deepEqual(s, { found: true, visible: true, tags: 1, all: 1 });
	});
});

test('the highlight blinks and goes away by itself', async () => {
	await withPage(async (b) => {
		await deliver(b, { type: 'ldModel', model: { name: 'R', rungs }, title: 'R', readOnly: true });
		await deliver(b, { type: 'reveal', kind: 'rung', where: 'rung 30', tag: 'wanted' });
		await sleep(700);
		assert.equal((await state(b, 'svg[data-kind="rung"][data-id="30"]'))?.all, 1);
		await sleep(1900);
		assert.equal((await state(b, 'svg[data-kind="rung"][data-id="30"]'))?.all, 0);
	});
});

test('reveal scrolls a chart to the step of an action, then to a transition', async () => {
	await withPage(async (b) => {
		await deliver(b, { type: 'sfcModel', model: { name: 'C', steps, trans, actions: [] }, title: 'C', readOnly: true });
		await deliver(b, { type: 'reveal', kind: 'action', where: 'action A[12]' });
		await sleep(700);
		let s = await state(b, 'g.step[data-id="st:S[12]"]');
		assert.ok(s?.found && s.visible && s.all === 1, JSON.stringify(s));
		await deliver(b, { type: 'reveal', kind: 'transition', where: 'transition T.2' });
		await sleep(700);
		s = await state(b, '[data-kind="transition"][data-id="tr:T.2"]');
		assert.ok(s?.found && s.visible && s.all === 1, JSON.stringify(s));
	});
});
