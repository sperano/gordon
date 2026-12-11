// fonderie's image-build queues, as the web API relays them (the builds
// query, subscription and cancelBuild mutation): the types, the
// operations, and the cancel's outcome in words.
import { graphql, type Fetch } from './api';

/** OFF: no fonderie configured; CONNECTING: the web mode heard nothing yet;
 * UP: the snapshot is live; DOWN: fonderie went away, the snapshot is the last one heard. */
export type BuildsStatus = 'OFF' | 'CONNECTING' | 'UP' | 'DOWN';

/** One build request; state, kind and source are fonderie's strings as sent. */
/** A build a task's merge started, as the task page shows it (Task.builds). */
export type TaskBuild = Pick<Build, 'id' | 'image' | 'environment' | 'state' | 'result'>;

/** The fields of Task.builds the task page reads. */
export const TASK_BUILD_FIELDS = 'id image environment state result';

export interface Build {
	id: string;
	image: string;
	environment: string;
	/** manual or branch-head. */
	kind: string;
	ref: string;
	branch: string | null;
	sha: string | null;
	/** queued, waiting, running, succeeded, failed, superseded, deferred or cancelled. */
	state: string;
	reason: string | null;
	requestedBy: string;
	/** api, push or reconcile. */
	source: string;
	attempt: number;
	taskName: string | null;
	createdAt: string;
	notBefore: string | null;
	startedAt: string | null;
	finishedAt: string | null;
	cancelledBy: string | null;
	/** The ids of the branch-head builds this one absorbed. */
	mergedIds: string[];
	/** The runner's result, as JSON text. */
	result: string | null;
}

/** One (image, environment) queue. */
export interface BuildQueue {
	image: string;
	environment: string;
	running: Build | null;
	/** In start order. */
	pending: Build[];
	/** The last ones, newest first. */
	finished: Build[];
}

/** A BuildKit builder's latest probe. */
export interface Builder {
	platform: string;
	address: string;
	/** healthy, unreachable or refused. */
	state: string;
	/** 0 unless healthy. */
	workers: number;
	checkedAt: string;
	/** When the current state began. */
	since: string;
	error: string | null;
}

export interface BuildSnapshot {
	generatedAt: string;
	/** Null when fonderie's probes are off; empty until their first round ends. */
	builders: Builder[] | null;
	queues: BuildQueue[];
}

export interface Builds {
	status: BuildsStatus;
	/** When fonderie went down, for DOWN. */
	downSince: string | null;
	/** Null while OFF and before the first snapshot. */
	snapshot: BuildSnapshot | null;
}

const BUILD_FIELDS = `id image environment kind ref branch sha state reason requestedBy source
      attempt taskName createdAt notBefore startedAt finishedAt cancelledBy mergedIds result`;

const BUILDS_FIELDS = `status downSince
    snapshot {
      generatedAt
      builders { platform address state workers checkedAt since error }
      queues {
        image environment
        running { ${BUILD_FIELDS} }
        pending { ${BUILD_FIELDS} }
        finished { ${BUILD_FIELDS} }
      }
    }`;

/** The page's live data: the builds now, then at each change. */
export const BUILDS_SUBSCRIPTION = `subscription Builds {
  builds { ${BUILDS_FIELDS} }
}`;

/** The navigation's question: is the builds page on at all. */
export const BUILDS_STATUS_QUERY = `query BuildsStatus { builds { status } }`;

export const CANCEL_BUILD_MUTATION = `mutation CancelBuild($id: String!) {
  cancelBuild(id: $id) { outcome message problems state }
}`;

/** Reads whether the deployment configures fonderie (OFF hides the page's link). */
export async function loadBuildsStatus(fetchFn: Fetch): Promise<BuildsStatus> {
	return (await graphql<{ builds: { status: BuildsStatus } }>(fetchFn, BUILDS_STATUS_QUERY)).builds.status;
}

export type CancelOutcome = 'CANCELLED' | 'INVALID' | 'NOT_FOUND' | 'NOT_CANCELLABLE';

export interface CancelResult {
	outcome: CancelOutcome;
	/** fonderie's error, for NOT_FOUND and NOT_CANCELLABLE (and INVALID without problems). */
	message: string | null;
	/** What fonderie refused, for INVALID. */
	problems: string[];
	/** The finished build's state, for NOT_CANCELLABLE. */
	state: string | null;
}

/** Asks fonderie, through the web API, to cancel build id. */
export async function cancelBuild(fetchFn: Fetch, id: string): Promise<CancelResult> {
	return (await graphql<{ cancelBuild: CancelResult }>(fetchFn, CANCEL_BUILD_MUTATION, { id })).cancelBuild;
}

/** What the page says of a cancel fonderie answered. */
export function cancelText(id: string, r: CancelResult): string {
	switch (r.outcome) {
		case 'CANCELLED':
			return `Build ${id} cancelled.`;
		case 'NOT_CANCELLABLE':
			return r.state ? `Build ${id} already finished (${r.state}).` : `Build ${id} already finished.`;
		case 'NOT_FOUND':
			return `Build ${id} not found.`;
		case 'INVALID': {
			const why = r.problems.length > 0 ? r.problems.join('; ') : (r.message ?? '');
			return why ? `fonderie refused to cancel build ${id}: ${why}.` : `fonderie refused to cancel build ${id}.`;
		}
	}
}

/** The tone of a cancel's answer: done, nothing left to cancel, or refused. */
export function cancelTone(r: Pick<CancelResult, 'outcome'>): 'success' | 'warning' | 'danger' {
	switch (r.outcome) {
		case 'CANCELLED':
			return 'success';
		case 'NOT_CANCELLABLE':
		case 'NOT_FOUND':
			return 'warning';
		case 'INVALID':
			return 'danger';
	}
}
