// Gordon's image-build queues, as the web API reads them from the store
// (the builds query, subscription and cancelBuild mutation): the types,
// the operations, and the cancel's outcome in words.
import { graphql, type Fetch } from './api';
import { outcomeFrom, type ApiOutcome, type Outcome } from './commands';
import { CREATE_POLL_LIMIT_MS, CREATE_POLL_MS, watchCreate, type Watched } from './newtaskoutcome';

/** A build a task's merge started, as the task page shows it (Task.builds). */
export type TaskBuild = Pick<Build, 'id' | 'image' | 'environment' | 'state' | 'result'>;

/** The fields of Task.builds the task page reads. */
export const TASK_BUILD_FIELDS = 'id image environment state result';

/** One build request; state, artifact, kind and source are the store's strings as sent. */
export interface Build {
	id: string;
	image: string;
	environment: string;
	/** image (a container image) or testflight (an iOS app uploaded to TestFlight). */
	artifact: string;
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
	/** The node its Task's pod ran on; null while unknown. Read by the builds query and subscription only. */
	node: string | null;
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
	/** Empty while the worker's probes are off and before their first round ends. */
	builders: Builder[];
	queues: BuildQueue[];
}

export interface Builds {
	snapshot: BuildSnapshot;
}

const BUILD_FIELDS = `id image environment artifact kind ref branch sha state reason requestedBy source
      attempt taskName createdAt notBefore startedAt finishedAt cancelledBy mergedIds result node`;

const BUILDS_FIELDS = `snapshot {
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

/** The navigation's question: can the builds be read at all (a light read of the snapshot's time). */
export const BUILDS_AVAILABLE_QUERY = `query BuildsStatus { builds { snapshot { generatedAt } } }`;

export const CANCEL_BUILD_MUTATION = `mutation CancelBuild($id: String!, $key: String!) {
  cancelBuild(id: $id, key: $key) { build duplicate }
}`;

export const CANCEL_OUTCOME_QUERY = `query CancelBuildOutcome($key: String!) {
  cancelBuildOutcome(key: $key) { state unchanged reason }
}`;

/** Reads the builds once: true when they answered (the page's link shows), else it rejects. */
export async function loadBuildsAvailable(fetchFn: Fetch): Promise<boolean> {
	await graphql<{ builds: { snapshot: { generatedAt: string } } }>(fetchFn, BUILDS_AVAILABLE_QUERY);
	return true;
}

/** A stored cancelBuild. */
export interface CancelReceipt {
	build: string;
	/** The key was sent before: the first cancel under it stands. */
	duplicate: boolean;
}

/** Stores the cancel of build id under key; the worker decides it afterwards. */
export async function cancelBuild(fetchFn: Fetch, id: string, key: string): Promise<CancelReceipt> {
	return (await graphql<{ cancelBuild: CancelReceipt }>(fetchFn, CANCEL_BUILD_MUTATION, { id, key })).cancelBuild;
}

/** What became of the cancel stored under key: recorded once the build is cancelled. */
export async function cancelOutcome(fetchFn: Fetch, key: string): Promise<Outcome> {
	return outcomeFrom((await graphql<{ cancelBuildOutcome: ApiOutcome }>(fetchFn, CANCEL_OUTCOME_QUERY, { key })).cancelBuildOutcome);
}

/**
 * Sends the cancel of build id under key, then asks its outcome every
 * pollMs until it is decided or limitMs passed (unknown). A failed send
 * rejects; the same key may be sent again.
 */
export async function cancelAndWatch(
	fetchFn: Fetch,
	id: string,
	key: string,
	pollMs = CREATE_POLL_MS,
	limitMs = CREATE_POLL_LIMIT_MS
): Promise<Watched> {
	await cancelBuild(fetchFn, id, key);
	return new Promise<Watched>((resolve) => {
		watchCreate(() => cancelOutcome(fetchFn, key), resolve, pollMs, limitMs);
	});
}

/** What the page says of a cancel's outcome. */
export function cancelText(id: string, o: Watched): string {
	switch (o.state) {
		case 'recorded':
			return `Build ${id} cancelled.`;
		case 'refused':
			switch (o.reason) {
				case 'build-finished':
					return `Build ${id} already finished.`;
				case 'build-not-found':
					return `Build ${id} not found.`;
				case 'image-builds-off':
					return `Image builds are off: build ${id} was not cancelled.`;
				default:
					return `Cancel of build ${id} refused: ${o.reason}.`;
			}
		case 'failed':
			return `Could not cancel build ${id}: ${o.reason}.`;
		case 'waiting':
		case 'unknown':
			return `The cancel of build ${id} is still pending: Gordon has not said yet what became of it.`;
	}
}

/** The tone of a cancel's answer: done, nothing left to cancel or still pending, or refused. */
export function cancelTone(o: Watched): 'success' | 'warning' | 'danger' {
	switch (o.state) {
		case 'recorded':
			return 'success';
		case 'waiting':
		case 'unknown':
			return 'warning';
		case 'refused':
			return REFUSALS_NOTHING_TO_CANCEL.includes(o.reason) ? 'warning' : 'danger';
		case 'failed':
			return 'danger';
	}
}

/** The refusal reasons that mean there was nothing to cancel, not that the cancel was wrong. */
const REFUSALS_NOTHING_TO_CANCEL = ['build-finished', 'build-not-found', 'image-builds-off'];
