// Builds for the tests: every field set, overridable.
import type { Build, BuildQueue, Builder, Builds, BuildSnapshot, CancelResult } from './builds';

export function build(over: Partial<Build> = {}): Build {
	return {
		id: '20261209-120000-ab12',
		image: 'puckdb',
		environment: 'hollingsworth',
		kind: 'manual',
		ref: 'main',
		branch: null,
		sha: '0123456789abcdef0123456789abcdef01234567',
		state: 'running',
		reason: null,
		requestedBy: 'eric',
		source: 'api',
		attempt: 1,
		taskName: null,
		createdAt: '2026-12-09T11:50:00Z',
		notBefore: null,
		startedAt: '2026-12-09T11:55:00Z',
		finishedAt: null,
		cancelledBy: null,
		mergedIds: [],
		result: null,
		...over
	};
}

export function queue(over: Partial<BuildQueue> = {}): BuildQueue {
	return { image: 'puckdb', environment: 'hollingsworth', running: null, pending: [], finished: [], ...over };
}

export function builder(over: Partial<Builder> = {}): Builder {
	return {
		platform: 'linux/amd64',
		address: 'tcp://buildkit-amd64:1234',
		state: 'healthy',
		workers: 1,
		checkedAt: '2026-12-09T11:59:30Z',
		since: '2026-12-09T08:00:00Z',
		error: null,
		...over
	};
}

export function snapshot(over: Partial<BuildSnapshot> = {}): BuildSnapshot {
	return { generatedAt: '2026-12-09T12:00:00Z', builders: [builder()], queues: [queue()], ...over };
}

export function builds(over: Partial<Builds> = {}): Builds {
	return { status: 'UP', downSince: null, snapshot: snapshot(), ...over };
}

export function cancelResult(over: Partial<CancelResult> = {}): CancelResult {
	return { outcome: 'CANCELLED', message: null, problems: [], state: null, ...over };
}
