// The agents' namespace's live pods (the pods query): the types, the
// read, the figures in words, and the page's stats summed from the pods.
import { graphql, type Fetch } from './api';

/** OFF: the deployment names no namespace; UP: read; DOWN: Kubernetes or the database did not answer. */
export type PodsStatus = 'OFF' | 'UP' | 'DOWN';

export type PodKind = 'RUN' | 'SESSION' | 'OTHER';

/** CPU in millicores, memory in bytes. */
export interface PodResources {
	cpuMillis: number;
	memoryBytes: number;
}

export interface Pod {
	name: string;
	kind: PodKind;
	description: string;
	/** The description naming the run's task by its title; null when the title is not known. */
	detail: string | null;
	taskId: string | null;
	project: string | null;
	agent: string | null;
	phase: string;
	node: string;
	createdAt: string;
	startedAt: string | null;
	ready: number;
	containers: number;
	restarts: number;
	requests: PodResources;
	limits: PodResources;
	usage: PodResources | null;
}

export interface Pods {
	status: PodsStatus;
	namespace: string;
	metrics: boolean;
	truncated: boolean;
	pods: Pod[];
}

const RESOURCES = 'cpuMillis memoryBytes';

export const PODS_QUERY = `query Pods {
  pods {
    status namespace metrics truncated
    pods {
      name kind description detail taskId project agent phase node createdAt startedAt ready containers restarts
      requests { ${RESOURCES} } limits { ${RESOURCES} } usage { ${RESOURCES} }
    }
  }
}`;

/** How often the pods page reads the pods again. */
export const PODS_REFRESH_MS = 10_000;

export const PODS_HREF = '/pods';

/** Reads the pods. */
export async function loadPods(fetchFn: Fetch): Promise<Pods> {
	return (await graphql<{ pods: Pods }>(fetchFn, PODS_QUERY)).pods;
}

/** Reads whether the pods page is on (its status alone). */
export async function loadPodsStatus(fetchFn: Fetch): Promise<PodsStatus> {
	return (await graphql<{ pods: { status: PodsStatus } }>(fetchFn, '{ pods { status } }')).pods.status;
}

const MILLIS_PER_CORE = 1000;
const KIB = 1024;
const MIB = KIB * KIB;
const GIB = MIB * KIB;
/** Below one core, a CPU figure is written in millicores. */
const CORE_DIGITS = 2;
const GIB_DIGITS = 1;

/** A CPU figure: "250m" under a core, "1.50 cores" from one. */
export function formatCores(millis: number): string {
	if (millis < MILLIS_PER_CORE) {
		return `${millis}m`;
	}
	const cores = (millis / MILLIS_PER_CORE).toFixed(CORE_DIGITS);
	return `${cores} ${millis === MILLIS_PER_CORE ? 'core' : 'cores'}`;
}

/** A memory figure: whole MiB while it rounds under a GiB, GiB to a tenth from there. */
export function formatMemory(bytes: number): string {
	const mib = Math.round(bytes / MIB);
	if (mib < KIB) {
		return `${mib} MiB`;
	}
	return `${(bytes / GIB).toFixed(GIB_DIGITS)} GiB`;
}

/** used as a whole percentage of of; null when of is 0 (nothing to compare to). */
export function percent(used: number, of: number): number | null {
	return of > 0 ? Math.round((used / of) * 100) : null;
}

/** A node's share of the pods. */
export interface NodeStats {
	node: string;
	pods: number;
	usage: PodResources;
}

/** The page's figures, summed over the pods. */
export interface PodStats {
	pods: number;
	running: number;
	pending: number;
	/** Every pod's usage summed: only those with a reading. */
	usage: PodResources;
	requests: PodResources;
	limits: PodResources;
	/** The requests of the pods with a reading: what usage is a share of. */
	meteredRequests: PodResources;
	/**
	 * By resource, the usage and the limits of the pods with a reading and
	 * a limit on that resource: what a share of the limits is read from.
	 */
	limited: { usage: PodResources; limits: PodResources };
	restarts: number;
	/** The pods using the most CPU and the most memory; null without a reading. */
	busiest: Pod | null;
	hungriest: Pod | null;
	/** The pod started longest ago (created, before it starts); null without pods. */
	oldest: Pod | null;
	/** By node, the most pods first, then by name; an unscheduled pod's node is "". */
	nodes: NodeStats[];
	/** The runs by agent: how many pods each agent variant has, the most first, then by name. */
	agents: [string, number][];
}

/** When p started, or was created before it starts. */
function since(p: Pod): number {
	return Date.parse(p.startedAt ?? p.createdAt);
}

function add(a: PodResources, b: PodResources): PodResources {
	return {
		cpuMillis: a.cpuMillis + b.cpuMillis,
		memoryBytes: a.memoryBytes + b.memoryBytes
	};
}

const NONE: PodResources = { cpuMillis: 0, memoryBytes: 0 };

/** l plus, for each resource limits sets, usage and limits. */
function addLimited(
	l: PodStats['limited'],
	usage: PodResources,
	limits: PodResources
): PodStats['limited'] {
	const cpu = limits.cpuMillis > 0;
	const memory = limits.memoryBytes > 0;
	return {
		usage: add(l.usage, {
			cpuMillis: cpu ? usage.cpuMillis : 0,
			memoryBytes: memory ? usage.memoryBytes : 0
		}),
		limits: add(l.limits, {
			cpuMillis: cpu ? limits.cpuMillis : 0,
			memoryBytes: memory ? limits.memoryBytes : 0
		})
	};
}

/** The figures of pods. */
export function podStats(pods: Pod[]): PodStats {
	const s: PodStats = {
		pods: pods.length,
		running: 0,
		pending: 0,
		usage: NONE,
		requests: NONE,
		limits: NONE,
		meteredRequests: NONE,
		limited: { usage: NONE, limits: NONE },
		restarts: 0,
		busiest: null,
		hungriest: null,
		oldest: null,
		nodes: [],
		agents: []
	};
	const nodes = new Map<string, NodeStats>();
	const agents = new Map<string, number>();
	for (const p of pods) {
		s.running += p.phase === 'Running' ? 1 : 0;
		s.pending += p.phase === 'Pending' ? 1 : 0;
		s.requests = add(s.requests, p.requests);
		s.limits = add(s.limits, p.limits);
		s.restarts += p.restarts;
		const n = nodes.get(p.node) ?? { node: p.node, pods: 0, usage: NONE };
		n.pods++;
		if (p.usage) {
			s.usage = add(s.usage, p.usage);
			s.meteredRequests = add(s.meteredRequests, p.requests);
			s.limited = addLimited(s.limited, p.usage, p.limits);
			n.usage = add(n.usage, p.usage);
			if (!s.busiest?.usage || p.usage.cpuMillis > s.busiest.usage.cpuMillis) {
				s.busiest = p;
			}
			if (!s.hungriest?.usage || p.usage.memoryBytes > s.hungriest.usage.memoryBytes) {
				s.hungriest = p;
			}
		}
		nodes.set(p.node, n);
		if (!s.oldest || since(p) < since(s.oldest)) {
			s.oldest = p;
		}
		if (p.kind === 'RUN' && p.agent) {
			agents.set(p.agent, (agents.get(p.agent) ?? 0) + 1);
		}
	}
	s.nodes = [...nodes.values()].sort((a, b) => b.pods - a.pods || a.node.localeCompare(b.node));
	s.agents = [...agents.entries()].sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]));
	return s;
}
