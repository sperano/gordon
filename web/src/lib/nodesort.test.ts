import { describe, expect, it } from 'vitest';
import {
	DEFAULT_NODE_SORT,
	loadNodeSort,
	nextNodeSort,
	NODE_SORT_STORAGE_KEY,
	nodeLabel,
	saveNodeSort,
	sortNodes,
	type NodeSort,
	type NodeSortColumn
} from './nodesort';
import type { NodeStats } from './pods';

const a: NodeStats = {
	node: 'node-a',
	pods: 2,
	usage: { cpuMillis: 100, memoryBytes: 300 }
};
const b: NodeStats = {
	node: 'Node-b',
	pods: 1,
	usage: { cpuMillis: 500, memoryBytes: 100 }
};
const none: NodeStats = {
	node: '',
	pods: 2,
	usage: { cpuMillis: 0, memoryBytes: 0 }
};

const names = (sort: NodeSort) => sortNodes([b, none, a], sort).map(nodeLabel);

describe('nodeLabel', () => {
	it('names a node, and the pods not scheduled yet', () => {
		expect(nodeLabel(a)).toBe('node-a');
		expect(nodeLabel(none)).toBe('unscheduled');
	});
});

describe('sortNodes', () => {
	it.each<[NodeSortColumn, string[]]>([
		// By the name shown, case aside ("node-a" before "Node-b", which a
		// code-point compare puts first): "unscheduled" after the nodes.
		['node', ['node-a', 'Node-b', 'unscheduled']],
		// Ties (2 pods each) by the name shown.
		['pods', ['Node-b', 'node-a', 'unscheduled']],
		['cpu', ['unscheduled', 'node-a', 'Node-b']],
		['memory', ['unscheduled', 'Node-b', 'node-a']]
	])('sorts by %s ascending', (column, want) => {
		expect(names({ column, direction: 'asc' })).toEqual(want);
	});

	it('reverses the order descending, ties still by name ascending', () => {
		expect(names(DEFAULT_NODE_SORT)).toEqual(['node-a', 'unscheduled', 'Node-b']);
		expect(names({ column: 'cpu', direction: 'desc' })).toEqual(['Node-b', 'node-a', 'unscheduled']);
	});

	it('breaks ties by the name shown, case aside', () => {
		// Equal pods: a code-point compare would put "Node-b" first.
		const tied: NodeStats = { ...b, pods: a.pods };
		expect(sortNodes([tied, a], { column: 'pods', direction: 'asc' }).map(nodeLabel)).toEqual(['node-a', 'Node-b']);
		expect(sortNodes([tied, a], DEFAULT_NODE_SORT).map(nodeLabel)).toEqual(['node-a', 'Node-b']);
	});

	it('leaves its input in place', () => {
		const input = [b, none, a];
		sortNodes(input, DEFAULT_NODE_SORT);
		expect(input).toEqual([b, none, a]);
	});
});

describe('nextNodeSort', () => {
	it('reverses the sorted column', () => {
		expect(nextNodeSort({ column: 'pods', direction: 'desc' }, 'pods')).toEqual({ column: 'pods', direction: 'asc' });
		expect(nextNodeSort({ column: 'node', direction: 'asc' }, 'node')).toEqual({
			column: 'node',
			direction: 'desc'
		});
	});

	it.each<[NodeSortColumn, NodeSort['direction']]>([
		['node', 'asc'],
		['pods', 'desc'],
		['cpu', 'desc'],
		['memory', 'desc']
	])('starts %s %s', (column, direction) => {
		const from: NodeSort =
			column === 'node' ? { column: 'pods', direction: 'asc' } : { column: 'node', direction: 'asc' };
		expect(nextNodeSort(from, column)).toEqual({ column, direction });
	});
});

describe('loadNodeSort', () => {
	it('reads the kept sort', () => {
		localStorage.setItem(NODE_SORT_STORAGE_KEY, '{"column":"memory","direction":"asc","extra":1}');
		expect(loadNodeSort(localStorage)).toEqual({
			column: 'memory',
			direction: 'asc'
		});
		localStorage.clear();
	});

	it.each([
		['unset', null],
		['not JSON', '{'],
		// A pod column the nodes table does not have.
		['a pod column', '{"column":"restarts","direction":"asc"}'],
		['an unknown direction', '{"column":"pods","direction":"up"}']
	])('falls back to the most pods first when %s', (_, value) => {
		if (value !== null) {
			localStorage.setItem(NODE_SORT_STORAGE_KEY, value);
		}
		expect(loadNodeSort(localStorage)).toEqual({
			column: 'pods',
			direction: 'desc'
		});
		localStorage.clear();
	});

	it('falls back when the store refuses to read', () => {
		const refusing = {
			getItem: () => {
				throw new Error('denied');
			}
		} as unknown as Storage;
		expect(loadNodeSort(refusing)).toEqual(DEFAULT_NODE_SORT);
		expect(loadNodeSort(undefined)).toEqual(DEFAULT_NODE_SORT);
	});
});

describe('saveNodeSort', () => {
	it('keeps the sort as JSON under its own key', () => {
		saveNodeSort(localStorage, { column: 'cpu', direction: 'desc' });
		expect(localStorage.getItem('gordon.pods.nodeSort')).toBe('{"column":"cpu","direction":"desc"}');
		expect(localStorage.getItem('gordon.pods.sort')).toBeNull();
		localStorage.clear();
	});

	it('ignores a store that refuses to write', () => {
		const refusing = {
			setItem: () => {
				throw new Error('full');
			}
		} as unknown as Storage;
		expect(() => saveNodeSort(refusing, DEFAULT_NODE_SORT)).not.toThrow();
	});
});
