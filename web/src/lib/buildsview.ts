// What the builds page draws of Gordon's snapshot: the queue order, the
// short forms and the tones, carried over from Vigie's Builds view. The
// states are the store's words: the page only picks each one's tone.
import type { Build, BuildQueue, Builder } from './builds';
import { formatTime } from '../run/lib/format';
import { age } from './inbox';

/** Starts the builds page's fragment naming one build: /builds#build-<id>. */
export const BUILD_FRAGMENT_PREFIX = 'build-';

/** The builds page's link to build id: the page scrolls to it and opens its output. */
export function buildHref(id: string): string {
	return `/builds#${BUILD_FRAGMENT_PREFIX}${encodeURIComponent(id)}`;
}

/** The build id a location hash (`#build-<id>`) names; undefined for any other hash. */
export function buildTarget(hash: string): string | undefined {
	const prefix = `#${BUILD_FRAGMENT_PREFIX}`;
	if (!hash.startsWith(prefix) || hash.length === prefix.length) {
		return undefined;
	}
	try {
		return decodeURIComponent(hash.slice(prefix.length));
	} catch {
		return undefined;
	}
}

/** The characters of a commit SHA shown; the full one is in its title. */
export const SHORT_SHA_LENGTH = 7;
/** The platform prefix the builder list leaves out. */
const PLATFORM_PREFIX = 'linux/';
/** The runner's status of a build whose image was already pinned. */
export const ALREADY_PINNED = 'already-pinned';
/** Joins a row's facts. */
export const FACT_SEP = ' · ';

const SECOND = 1000;
const MINUTE = 60 * SECOND;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

const SPAN_UNITS: readonly { suffix: string; ms: number }[] = [
	{ suffix: 'd', ms: DAY },
	{ suffix: 'h', ms: HOUR },
	{ suffix: 'm', ms: MINUTE }
];

/** A span in its largest whole unit (`45s`, `12m`, `3h`, `2d`); unlike `age()`, it writes seconds. */
export function formatSpan(ms: number): string {
	const span = Math.max(ms, 0);
	for (const unit of SPAN_UNITS) {
		if (span >= unit.ms) {
			return `${Math.floor(span / unit.ms)}${unit.suffix}`;
		}
	}
	return `${Math.floor(span / SECOND)}s`;
}

/** A queue's identity, which its card keeps across snapshots. */
export function queueKey(q: Pick<BuildQueue, 'image' | 'environment'>): string {
	return `${q.image}\u0000${q.environment}`;
}

/** Whether a queue has a build running or waiting. */
export function queueActive(q: Pick<BuildQueue, 'running' | 'pending'>): boolean {
	return q.running !== null || q.pending.length > 0;
}

/** The cards' order: active queues first, then Gordon's (image, environment) order. */
export function orderQueues(queues: readonly BuildQueue[]): BuildQueue[] {
	return queues
		.map((q, i) => ({ q, i }))
		.sort((a, b) => Number(queueActive(b.q)) - Number(queueActive(a.q)) || a.i - b.i)
		.map(({ q }) => q);
}

export function shortSha(sha: string): string {
	return sha.slice(0, SHORT_SHA_LENGTH);
}

/** `api · eric`: where the request came from and who made it. */
export function requestText(b: Pick<Build, 'source' | 'requestedBy'>): string {
	return [b.source, b.requestedBy].filter((p) => p !== '').join(FACT_SEP);
}

export function platformLabel(platform: string): string {
	return platform.startsWith(PLATFORM_PREFIX) ? platform.slice(PLATFORM_PREFIX.length) : platform;
}

/** The chip tones of the app's theme (app.css `.chip.<tone>`). */
export type Tone = 'neutral' | 'info' | 'success' | 'warning' | 'attention' | 'danger' | 'running';

const BUILDER_TONES: Readonly<Record<string, Tone>> = {
	healthy: 'success',
	refused: 'attention',
	unreachable: 'danger'
};

/** A builder's tone; a state this page does not know asks for attention. */
export function builderTone(b: Pick<Builder, 'state'>): Tone {
	return BUILDER_TONES[b.state] ?? 'attention';
}

export function workersText(n: number): string {
	return n === 1 ? '1 worker' : `${n} workers`;
}

/** The part of the runner's result JSON the page shows; '' when unset. */
export interface BuildResult {
	/** The runner's status, more precise than the state (`already-pinned`). */
	status: string;
	/** The step that failed. */
	step: string;
	error: string;
	/** The pin pull request's http(s) URL. */
	pinPullRequest: string;
	/** The TestFlight build number a TestFlight upload got. */
	testflightBuild: string;
}

const EMPTY_RESULT: BuildResult = { status: '', step: '', error: '', pinPullRequest: '', testflightBuild: '' };

/** A build number as the runner writes it: digits, or a whole number. */
function buildNumber(value: unknown): string {
	if (typeof value === 'number') {
		return Number.isSafeInteger(value) && value >= 0 ? String(value) : '';
	}
	return typeof value === 'string' && /^\d+$/.test(value) ? value : '';
}

function webURL(value: unknown): string {
	if (typeof value !== 'string') {
		return '';
	}
	try {
		const url = new URL(value);
		return url.protocol === 'https:' || url.protocol === 'http:' ? url.href : '';
	} catch {
		return '';
	}
}

/** The result's fields the page shows: a field of another type, a
 * result that is not a JSON object, or a pin link that is not http(s)
 * counts as unset. */
export function parseResult(result: string | null): BuildResult {
	if (!result) {
		return EMPTY_RESULT;
	}
	let r: unknown;
	try {
		r = JSON.parse(result);
	} catch {
		return EMPTY_RESULT;
	}
	if (typeof r !== 'object' || r === null || Array.isArray(r)) {
		return EMPTY_RESULT;
	}
	const o = r as Record<string, unknown>;
	const text = (key: string) => (typeof o[key] === 'string' ? (o[key] as string) : '');
	return {
		status: text('status'),
		step: text('step'),
		error: text('error'),
		pinPullRequest: webURL(o['pinPullRequest']),
		testflightBuild: buildNumber(o['testflightBuild'])
	};
}

/** The artifact a TestFlight upload's row names: `TestFlight build 10003`
 * once the runner wrote the number, `TestFlight` before; empty for an image. */
export function artifactText(b: Pick<Build, 'artifact' | 'result'>): string {
	if (b.artifact !== 'testflight') {
		return '';
	}
	const n = parseResult(b.result).testflightBuild;
	return n === '' ? 'TestFlight' : `TestFlight build ${n}`;
}

/** A finished build's state as shown: the runner's `already-pinned` says more than `succeeded`. */
export function finishedLabel(b: Pick<Build, 'state' | 'result'>): string {
	return b.state === 'succeeded' && parseResult(b.result).status === ALREADY_PINNED ? ALREADY_PINNED : b.state;
}

const STATE_TONES: Readonly<Record<string, Tone>> = {
	queued: 'info',
	waiting: 'warning',
	running: 'running',
	succeeded: 'success',
	[ALREADY_PINNED]: 'success',
	superseded: 'neutral',
	deferred: 'attention',
	cancelled: 'neutral',
	failed: 'danger'
};

/** A build's tone by its shown state; a state this page does not know asks for attention. */
export function stateTone(b: Pick<Build, 'state' | 'result'>): Tone {
	return STATE_TONES[finishedLabel(b)] ?? 'attention';
}

/** `attempt 2` for a retried build, else empty. */
export function attemptText(b: Pick<Build, 'attempt'>): string {
	return b.attempt > 1 ? `attempt ${b.attempt}` : '';
}

/** `+2 merged` when the build stands for other requests too, else empty. */
export function mergedText(b: Pick<Build, 'mergedIds'>): string {
	return b.mergedIds.length === 0 ? '' : `+${b.mergedIds.length} merged`;
}

/** `due in 3m` while notBefore is ahead of now, else empty. */
export function dueText(b: Pick<Build, 'notBefore'>, now: number): string {
	if (!b.notBefore) {
		return '';
	}
	const ahead = Date.parse(b.notBefore) - now;
	return ahead > 0 ? `due in ${formatSpan(ahead)}` : '';
}

/** An RFC 3339 time with its zone, as Gordon writes one into a reason. */
const REASON_TIME = /\d{4}-\d{2}-\d{2}T\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?(?:Z|[+-]\d{2}:\d{2})/g;

/** A reason with each RFC 3339 time in it written for the reader:
 * `quiet window until Dec 10, 2026, 23:55 UTC (in 3h)`, the span only
 * while the time is ahead of now. */
export function reasonText(reason: string, now: number): string {
	return reason.replace(REASON_TIME, (time) => {
		const ahead = Date.parse(time) - now;
		const at = formatTime(time);
		return ahead > 0 ? `${at} (in ${formatSpan(ahead)})` : at;
	});
}

/** `took 9m`, empty unless the build both started and finished. */
export function durationText(b: Pick<Build, 'startedAt' | 'finishedAt'>): string {
	return b.startedAt && b.finishedAt ? `took ${formatSpan(Date.parse(b.finishedAt) - Date.parse(b.startedAt))}` : '';
}

/** A failure's `step: error`, else its reason, else empty. */
export function failureText(b: Pick<Build, 'state' | 'reason' | 'result'>): string {
	if (b.state !== 'failed') {
		return '';
	}
	const { step, error } = parseResult(b.result);
	if (error !== '') {
		return step === '' ? error : `${step}: ${error}`;
	}
	return b.reason ?? '';
}

/** The moment a row's age counts from, and the word before it. */
export interface Moment {
	label: string;
	at: string;
}

/** A build's age: finished, else started, else queued. */
export function momentOf(b: Pick<Build, 'createdAt' | 'startedAt' | 'finishedAt'>): Moment {
	if (b.finishedAt) {
		return { label: 'finished', at: b.finishedAt };
	}
	if (b.startedAt) {
		return { label: 'started', at: b.startedAt };
	}
	return { label: 'queued', at: b.createdAt };
}

/** `started 5m ago`, as the app's ages write it. */
export function momentText(m: Moment, now: number): string {
	return `${m.label} ${age(m.at, now)}`;
}

/** A row's cancel controls, for a build that can be cancelled now. */
export interface CancelControls {
	/** The cancel waits for Confirm or Keep. */
	confirming: boolean;
	/** The cancel was sent and Gordon has not said what became of it yet. */
	cancelling: boolean;
	onask: () => void;
	onconfirm: () => void;
	onkeep: () => void;
}
