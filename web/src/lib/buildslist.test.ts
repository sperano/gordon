import { describe, expect, it } from 'vitest';
import { build, queue } from './builds.fixture';
import { BUILDS_VIEW_STORAGE_KEY, listBuilds, loadBuildsView, saveBuildsView } from './buildslist';

function memory(items: Record<string, string> = {}): Storage {
	return {
		getItem: (k: string) => items[k] ?? null,
		setItem: (k: string, v: string) => void (items[k] = v),
		removeItem: (k: string) => void delete items[k],
		clear: () => undefined,
		key: () => null,
		length: 0
	} as Storage;
}

function refusing(): Storage {
	const fail = () => {
		throw new Error('SecurityError');
	};
	return { ...memory(), getItem: fail, setItem: fail } as Storage;
}

describe('loadBuildsView', () => {
	it.each<[string, Storage | undefined, string]>([
		['no store', undefined, 'queues'],
		['nothing stored', memory(), 'queues'],
		['the list', memory({ [BUILDS_VIEW_STORAGE_KEY]: 'list' }), 'list'],
		['the queues', memory({ [BUILDS_VIEW_STORAGE_KEY]: 'queues' }), 'queues'],
		['an unknown view', memory({ [BUILDS_VIEW_STORAGE_KEY]: 'grid' }), 'queues'],
		['a store that throws', refusing(), 'queues']
	])('reads %s as %s', (_what, store, view) => {
		expect(loadBuildsView(store)).toBe(view);
	});
});

describe('saveBuildsView', () => {
	it('keeps the view under its key', () => {
		const items: Record<string, string> = {};
		saveBuildsView(memory(items), 'list');
		expect(items).toEqual({ [BUILDS_VIEW_STORAGE_KEY]: 'list' });
	});

	it('ignores a store that refuses, or none', () => {
		expect(() => saveBuildsView(refusing(), 'list')).not.toThrow();
		expect(() => saveBuildsView(undefined, 'list')).not.toThrow();
	});
});

describe('listBuilds', () => {
	const finished = (id: string, finishedAt: string | null) => build({ id, state: 'succeeded', finishedAt });

	it('lists the running builds, then the pending ones, then the recent ones newest first across queues', () => {
		const idle = queue({
			image: 'vigie',
			finished: [finished('v-old', '2026-12-09T08:00:00Z'), finished('v-none', null)]
		});
		const busy = queue({
			image: 'puckdb',
			running: build({ id: 'p-run' }),
			pending: [build({ id: 'p-1', state: 'queued' }), build({ id: 'p-2', state: 'waiting' })],
			finished: [finished('p-new', '2026-12-09T11:00:00Z'), finished('p-mid', '2026-12-09T09:00:00Z')]
		});
		const other = queue({
			image: 'sillage',
			running: build({ id: 's-run' }),
			finished: [finished('s-none', null)]
		});
		expect(listBuilds([idle, busy, other]).map((r) => [r.build.id, r.place])).toEqual([
			['p-run', 'running'],
			['s-run', 'running'],
			['p-1', 'pending'],
			['p-2', 'pending'],
			['p-new', 'recent'],
			['p-mid', 'recent'],
			['v-old', 'recent'],
			['s-none', 'recent'],
			['v-none', 'recent']
		]);
	});

	it('lists nothing for no queue or idle empty ones', () => {
		expect(listBuilds([])).toEqual([]);
		expect(listBuilds([queue()])).toEqual([]);
	});
});
