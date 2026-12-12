import { describe, expect, it } from 'vitest';
import type { Fetch } from './api';
import { formatCores, formatMemory, loadPods, loadPodsStatus, percent, podStats, PODS_QUERY } from './pods';
import { pod, podsOf } from './pods.fixture';

const MIB = 1024 ** 2;
const GIB = 1024 ** 3;

describe('formatCores', () => {
	it.each([
		[0, '0m'],
		[250, '250m'],
		[999, '999m'],
		[1000, '1.00 core'],
		[1500, '1.50 cores'],
		[12_345, '12.35 cores']
	])('writes %d millicores as %s', (millis, want) => {
		expect(formatCores(millis)).toBe(want);
	});
});

describe('formatMemory', () => {
	it.each([
		[0, '0 MiB'],
		[200 * MIB, '200 MiB'],
		[1023 * MIB, '1023 MiB'],
		[GIB - MIB / 2, '1.0 GiB'],
		[GIB - 1, '1.0 GiB'],
		[GIB, '1.0 GiB'],
		[8.25 * GIB, '8.3 GiB']
	])('writes %d bytes as %s', (bytes, want) => {
		expect(formatMemory(bytes)).toBe(want);
	});
});

describe('percent', () => {
	it('is the whole share, null of nothing', () => {
		expect(percent(1500, 4000)).toBe(38);
		expect(percent(5, 0)).toBeNull();
	});
});

describe('podStats', () => {
	it('sums the pods, finds the busiest, hungriest and oldest, and groups by node and agent', () => {
		const a = pod({ name: 'a', agent: 'claude-opus', node: 'n2', restarts: 1 });
		const b = pod({
			name: 'b',
			agent: 'codex-sol',
			node: 'n1',
			startedAt: '2026-12-12T09:00:00Z',
			usage: { cpuMillis: 4000, memoryBytes: 100 * MIB }
		});
		const c = pod({
			name: 'c',
			agent: 'claude-opus',
			node: 'n2',
			phase: 'Pending',
			startedAt: null,
			usage: null
		});
		const s = pod({
			name: 's',
			kind: 'SESSION',
			agent: 'claude-opus',
			node: 'n1',
			taskId: null,
			restarts: 2
		});
		const st = podStats([a, b, c, s]);
		expect(st).toEqual({
			pods: 4,
			running: 3,
			pending: 1,
			usage: { cpuMillis: 7000, memoryBytes: 1124 * MIB },
			requests: { cpuMillis: 8000, memoryBytes: 8 * GIB },
			limits: { cpuMillis: 0, memoryBytes: 32 * GIB },
			meteredRequests: { cpuMillis: 6000, memoryBytes: 6 * GIB },
			limited: {
				usage: { cpuMillis: 0, memoryBytes: 1124 * MIB },
				limits: { cpuMillis: 0, memoryBytes: 24 * GIB }
			},
			restarts: 3,
			busiest: b,
			hungriest: a,
			oldest: b,
			nodes: [
				{
					node: 'n1',
					pods: 2,
					usage: { cpuMillis: 5500, memoryBytes: 612 * MIB }
				},
				{
					node: 'n2',
					pods: 2,
					usage: { cpuMillis: 1500, memoryBytes: 512 * MIB }
				}
			],
			agents: [
				['claude-opus', 2],
				['codex-sol', 1]
			]
		});
	});

	it('reads the share of the limits over the pods with a reading and a limit', () => {
		const limited = pod({
			name: 'limited',
			limits: { cpuMillis: 4000, memoryBytes: 2 * GIB },
			usage: { cpuMillis: 1000, memoryBytes: GIB }
		});
		const unlimited = pod({
			name: 'unlimited',
			limits: { cpuMillis: 0, memoryBytes: 0 },
			usage: { cpuMillis: 300, memoryBytes: 3 * GIB }
		});
		const unread = pod({ name: 'unread', usage: null });
		const st = podStats([limited, unlimited, unread]);
		expect(st.limited).toEqual({
			usage: { cpuMillis: 1000, memoryBytes: GIB },
			limits: { cpuMillis: 4000, memoryBytes: 2 * GIB }
		});
		expect(st.meteredRequests).toEqual({ cpuMillis: 4000, memoryBytes: 4 * GIB });
		expect(st.requests).toEqual({ cpuMillis: 6000, memoryBytes: 6 * GIB });
	});

	it('counts each resource only for the pods that limit it', () => {
		const cpuOnly = pod({
			name: 'cpu-only',
			limits: { cpuMillis: 4000, memoryBytes: 0 },
			usage: { cpuMillis: 1000, memoryBytes: GIB }
		});
		const memoryOnly = pod({
			name: 'memory-only',
			limits: { cpuMillis: 0, memoryBytes: 2 * GIB },
			usage: { cpuMillis: 300, memoryBytes: 512 * MIB }
		});
		expect(podStats([cpuOnly, memoryOnly]).limited).toEqual({
			usage: { cpuMillis: 1000, memoryBytes: 512 * MIB },
			limits: { cpuMillis: 4000, memoryBytes: 2 * GIB }
		});
	});

	it('orders nodes by pods then name, and agents by runs then name', () => {
		const st = podStats([
			pod({ name: 'a', node: 'n2', agent: 'claude-opus' }),
			pod({ name: 'b', node: 'n3', agent: 'codex-sol' }),
			pod({ name: 'c', node: 'n3', agent: 'codex-sol' }),
			pod({ name: 'd', node: 'n3', agent: 'amp' }),
			pod({ name: 'e', node: 'n1', agent: 'zed' })
		]);
		expect(st.nodes.map((n) => [n.node, n.pods])).toEqual([
			['n3', 3],
			['n1', 1],
			['n2', 1]
		]);
		expect(st.agents).toEqual([
			['codex-sol', 2],
			['amp', 1],
			['claude-opus', 1],
			['zed', 1]
		]);
	});

	it('takes a pod not started yet by its creation for the oldest', () => {
		const late = pod({ name: 'late', startedAt: '2026-12-12T11:00:00Z' });
		const unstarted = pod({
			name: 'unstarted',
			createdAt: '2026-12-12T10:30:00Z',
			startedAt: null
		});
		expect(podStats([late, unstarted]).oldest).toBe(unstarted);
	});

	it('has no busiest, hungriest or oldest without pods or readings', () => {
		expect(podStats([])).toMatchObject({
			pods: 0,
			busiest: null,
			hungriest: null,
			oldest: null,
			nodes: [],
			agents: []
		});
		const st = podStats([pod({ usage: null })]);
		expect(st.busiest).toBeNull();
		expect(st.hungriest).toBeNull();
		expect(st.usage).toEqual({ cpuMillis: 0, memoryBytes: 0 });
	});
});

describe('loadPods', () => {
	it('sends the pods query and answers its pods', async () => {
		const answer = podsOf([pod()]);
		const bodies: unknown[] = [];
		const fetchFn: Fetch = async (_input, init) => {
			bodies.push(JSON.parse(init.body as string));
			return new Response(JSON.stringify({ data: { pods: answer } }), {
				status: 200
			});
		};
		expect(await loadPods(fetchFn)).toEqual(answer);
		expect(bodies).toEqual([{ query: PODS_QUERY, variables: {} }]);
	});

	it('reads the status alone', async () => {
		const bodies: unknown[] = [];
		const fetchFn: Fetch = async (_input, init) => {
			bodies.push(JSON.parse(init.body as string));
			return new Response(JSON.stringify({ data: { pods: { status: 'OFF' } } }), { status: 200 });
		};
		expect(await loadPodsStatus(fetchFn)).toBe('OFF');
		expect(bodies).toEqual([{ query: '{ pods { status } }', variables: {} }]);
	});
});
