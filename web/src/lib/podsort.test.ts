import { describe, expect, it } from 'vitest';
import { pod } from './pods.fixture';
import {
	DEFAULT_POD_SORT,
	loadPodSort,
	nextPodSort,
	POD_SORT_STORAGE_KEY,
	savePodSort,
	sortPods,
	type PodSort,
	type PodSortColumn
} from './podsort';

const a = pod({
	name: 'a-pod',
	description: 'Zeta',
	phase: 'Running',
	node: 'node-b',
	startedAt: '2026-12-12T10:00:00Z',
	ready: 1,
	containers: 2,
	restarts: 3,
	usage: { cpuMillis: 100, memoryBytes: 300 }
});
const b = pod({
	name: 'B-pod',
	description: 'alpha',
	phase: 'Pending',
	node: '',
	createdAt: '2026-12-12T09:00:00Z',
	startedAt: null,
	ready: 0,
	containers: 0,
	restarts: 0,
	usage: null
});
const c = pod({
	name: 'c-pod',
	description: 'Mid',
	phase: 'Running',
	node: 'node-a',
	startedAt: '2026-12-12T11:00:00Z',
	ready: 2,
	containers: 2,
	restarts: 1,
	usage: { cpuMillis: 500, memoryBytes: 100 }
});

const names = (sort: PodSort) => sortPods([c, b, a], sort).map((p) => p.name);

describe('sortPods', () => {
	it.each<[PodSortColumn, string[]]>([
		['name', ['a-pod', 'B-pod', 'c-pod']],
		['description', ['B-pod', 'c-pod', 'a-pod']],
		['node', ['B-pod', 'c-pod', 'a-pod']],
		// Newest first: c started last, b only created (the earliest).
		['age', ['c-pod', 'a-pod', 'B-pod']],
		// A pod without usage sorts below every pod with a reading.
		['cpu', ['B-pod', 'a-pod', 'c-pod']],
		['memory', ['B-pod', 'c-pod', 'a-pod']],
		// The ready share: 0 containers reads as 0, 1/2 below 2/2.
		['ready', ['B-pod', 'a-pod', 'c-pod']],
		['restarts', ['B-pod', 'c-pod', 'a-pod']]
	])('sorts by %s ascending', (column, want) => {
		expect(names({ column, direction: 'asc' })).toEqual(want);
	});

	it('reverses the order descending', () => {
		expect(names({ column: 'cpu', direction: 'desc' })).toEqual(['c-pod', 'a-pod', 'B-pod']);
	});

	it('breaks ties by name ascending whatever the direction', () => {
		// a and c are Running, b Pending.
		expect(names({ column: 'phase', direction: 'asc' })).toEqual(['B-pod', 'a-pod', 'c-pod']);
		expect(names({ column: 'phase', direction: 'desc' })).toEqual(['a-pod', 'c-pod', 'B-pod']);
	});

	it('leaves its input in place', () => {
		const input = [c, b, a];
		sortPods(input, DEFAULT_POD_SORT);
		expect(input).toEqual([c, b, a]);
	});
});

describe('nextPodSort', () => {
	it('reverses the sorted column', () => {
		expect(nextPodSort({ column: 'name', direction: 'asc' }, 'name')).toEqual({
			column: 'name',
			direction: 'desc'
		});
		expect(nextPodSort({ column: 'cpu', direction: 'desc' }, 'cpu')).toEqual({
			column: 'cpu',
			direction: 'asc'
		});
	});

	it.each<[PodSortColumn, PodSort['direction']]>([
		['name', 'asc'],
		['description', 'asc'],
		['phase', 'asc'],
		['node', 'asc'],
		['age', 'desc'],
		['cpu', 'desc'],
		['memory', 'desc'],
		['ready', 'desc'],
		['restarts', 'desc']
	])('starts %s %s', (column, direction) => {
		expect(
			nextPodSort(
				DEFAULT_POD_SORT.column === column ? { column: 'restarts', direction: 'asc' } : DEFAULT_POD_SORT,
				column
			)
		).toEqual({
			column,
			direction
		});
	});
});

describe('loadPodSort', () => {
	it('reads the kept sort', () => {
		localStorage.setItem(POD_SORT_STORAGE_KEY, '{"column":"memory","direction":"desc","extra":1}');
		expect(loadPodSort(localStorage)).toEqual({
			column: 'memory',
			direction: 'desc'
		});
		localStorage.clear();
	});

	it.each([
		['unset', null],
		['not JSON', '{'],
		['not an object', '"name"'],
		['null', 'null'],
		['an unknown column', '{"column":"flags","direction":"asc"}'],
		['an unknown direction', '{"column":"name","direction":"up"}']
	])('falls back to the name order when %s', (_, value) => {
		if (value !== null) {
			localStorage.setItem(POD_SORT_STORAGE_KEY, value);
		}
		expect(loadPodSort(localStorage)).toEqual(DEFAULT_POD_SORT);
		localStorage.clear();
	});

	it('falls back without a store or when it refuses to read', () => {
		expect(loadPodSort(undefined)).toEqual(DEFAULT_POD_SORT);
		const refusing = {
			getItem: () => {
				throw new Error('denied');
			}
		} as unknown as Storage;
		expect(loadPodSort(refusing)).toEqual(DEFAULT_POD_SORT);
	});
});

describe('savePodSort', () => {
	it('keeps the sort as JSON', () => {
		savePodSort(localStorage, { column: 'age', direction: 'desc' });
		expect(localStorage.getItem(POD_SORT_STORAGE_KEY)).toBe('{"column":"age","direction":"desc"}');
		localStorage.clear();
	});

	it('ignores a store that refuses to write', () => {
		const refusing = {
			setItem: () => {
				throw new Error('full');
			}
		} as unknown as Storage;
		expect(() => savePodSort(refusing, DEFAULT_POD_SORT)).not.toThrow();
		expect(() => savePodSort(undefined, DEFAULT_POD_SORT)).not.toThrow();
	});
});
