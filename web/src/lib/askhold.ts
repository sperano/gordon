// An ask held back on its way to its Session, read from Gordon's hold
// notices (internal/asklane hold.go): the thread leaves those notices out
// and the ask's chip says where it stands instead.
import { noticeLines } from './notice';
import type { Entry } from './thread';

/** The detail of Gordon's notice naming why an ask waits (asklane.HoldDetail). */
export const ASK_HELD = 'ask-held';

/** The detail of Gordon's notice saying a held ask reached its Session (asklane.DeliveredDetail). */
export const ASK_DELIVERED = 'ask-delivered';

/** The key prefix of an ask's hold notices: ask-held/<session>/<value>/<n|delivered> (store.AskHoldKeyPrefix). */
const HOLD_KEY_PREFIX = 'ask-held/';

/** The last segment of the key of a held ask's delivered notice. */
const DELIVERED_SEGMENT = 'delivered';

/** Where a held ask stands, on its chip. */
export interface Hold {
	/** Appended to the chip's label. */
	label: string;
	tone: 'info' | 'danger' | 'neutral';
	/** The hold notice's text, the chip's tooltip. */
	text: string;
}

/**
 * The hold reasons, by the start of the notice's body (asklane executor.go:
 * "The ask is held: Session <name> <reason>" or "The ask is held: Gordon
 * could not ..."), so the Session's status message it may quote never
 * decides: a Session coming back up, busy or not reached in time is waited
 * for; a missing, failed or switched-off one needs the owner.
 */
const REASONS: ReadonlyArray<{
	start: RegExp;
	label: string;
	tone: Hold['tone'];
}> = [
	{
		start: /^The ask is held: Session \S+ is resuming /,
		label: 'relaunching session…',
		tone: 'info'
	},
	{
		start: /^The ask is held: Session \S+ is not ready /,
		label: 'relaunching session…',
		tone: 'info'
	},
	{
		start: /^The ask is held: Session \S+ is busy /,
		label: 'session busy, waiting…',
		tone: 'info'
	},
	{
		start: /^The ask is held: Gordon could not /,
		label: 'retrying…',
		tone: 'info'
	},
	{
		start: /^The ask is held: Session \S+ does not exist\./,
		label: 'held: no session',
		tone: 'danger'
	},
	{
		start: /^The ask is held: Session \S+ is suspended by its spec /,
		label: 'held: session suspended',
		tone: 'danger'
	},
	{
		start: /^The ask is held: Session \S+ failed\./,
		label: 'held: session failed',
		tone: 'danger'
	}
];

/** The label of a hold notice whose reason REASONS does not know. */
const UNKNOWN_HOLD: Pick<Hold, 'label' | 'tone'> = {
	label: 'held',
	tone: 'neutral'
};

/** Whether entry is one of Gordon's ask hold or delivered notices. */
export function isAskHoldNotice(entry: Pick<Entry, 'kind' | 'detail'>): boolean {
	return entry.kind === 'notice' && (entry.detail === ASK_HELD || entry.detail === ASK_DELIVERED);
}

/** The last segment of key when it keys a hold notice of the ask with value (<task>/<key>), else undefined. */
function holdSegment(key: string, value: string): string | undefined {
	if (!key.startsWith(HOLD_KEY_PREFIX)) {
		return undefined;
	}
	const rest = key.slice(HOLD_KEY_PREFIX.length);
	const slash = rest.indexOf('/');
	const tail = rest.slice(slash + 1);
	if (slash <= 0 || !tail.startsWith(value + '/')) {
		return undefined;
	}
	const segment = tail.slice(value.length + 1);
	return segment.includes('/') ? undefined : segment;
}

/**
 * The hold of the ask with value (<task>/<key>) by its latest hold notice
 * in entries: undefined when it has none or the latest says it reached its
 * Session.
 */
export function askHold(value: string, entries: Entry[]): Hold | undefined {
	let latest: Entry | undefined;
	for (const e of entries) {
		if (isAskHoldNotice(e) && e.key && holdSegment(e.key, value) !== undefined) {
			latest = e;
		}
	}
	if (!latest || holdSegment(latest.key ?? '', value) === DELIVERED_SEGMENT) {
		return undefined;
	}
	const body = latest.body;
	const reason = REASONS.find((r) => r.start.test(body)) ?? UNKNOWN_HOLD;
	return {
		label: reason.label,
		tone: reason.tone,
		text: noticeLines(body).join(' ')
	};
}
