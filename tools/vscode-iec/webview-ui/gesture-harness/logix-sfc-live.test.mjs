import { test } from 'node:test';
import assert from 'node:assert/strict';
import { recordClips, withPage, deliver, sleep } from './diagram-helpers.mjs';

// A Logix chart's active step is its step tag's .X bit, served under the
// program's name.

recordClips('logix-sfc-live');

const steps = [0, 1].map((i) => ({ id: `st:S[${i}]`, name: `S[${i}]`, initial: i === 0, line: 1, endLine: 1, actions: [] }));

test('a Logix step is lit by its .X in the program of the chart', async () => {
	await withPage(async (b) => {
		await deliver(b, { type: 'sfcModel', model: { name: 'C', scope: 'Program:Main', steps, trans: [], actions: [] }, title: 'C', readOnly: true });
		await deliver(b, { type: 'liveValues', enabled: true, fresh: true, values: { main_s: [{ X: false }, { X: true }] }, forced: {}, types: {} });
		await sleep(300);
		const active = await b.eval(`[...document.querySelectorAll('g.step.active')].map((g) => g.getAttribute('data-id'))`);
		assert.deepEqual(active, ['st:S[1]']);
	});
});
