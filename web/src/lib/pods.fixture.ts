// Fabricated pods for the pods tests.
import type { Pod, Pods } from './pods';

export function pod(over: Partial<Pod> = {}): Pod {
	return {
		name: 'grdn-7-example-impl-opus-abcde',
		kind: 'RUN',
		description: 'implementation of example task 7 with claude-opus',
		detail: 'implementation of example task "Fix the login" with claude-opus',
		taskId: '7',
		project: 'example',
		agent: 'claude-opus',
		phase: 'Running',
		node: 'node-a',
		createdAt: '2026-12-12T10:00:00Z',
		startedAt: '2026-12-12T10:01:00Z',
		ready: 2,
		containers: 2,
		restarts: 0,
		requests: { cpuMillis: 2000, memoryBytes: 2 * 1024 ** 3 },
		limits: { cpuMillis: 0, memoryBytes: 8 * 1024 ** 3 },
		usage: { cpuMillis: 1500, memoryBytes: 512 * 1024 ** 2 },
		...over
	};
}

export function podsOf(list: Pod[], over: Partial<Pods> = {}): Pods {
	return {
		status: 'UP',
		namespace: 'agents',
		metrics: true,
		truncated: false,
		pods: list,
		...over
	};
}
