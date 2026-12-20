// The replies of asks still streaming: the task's event stream sends each
// ask's draft (event draft) whenever its Session's turn changed its text, and
// the thread shows it at its end until the reply's entry comes.
import type { Progress } from './commands';
import type { Entry } from './thread';

/** An ask's reply so far, as the stream sends it: under its reply's transcript key. */
export interface Draft {
	key: string;
	author: string;
	body: string;
	at: string;
}

/** The chip a draft shows: its reply is still being written. */
export const DRAFT_PROGRESS: Progress = { label: 'answering…', tone: 'info' };

/** Replaces the draft of d's key in drafts, or adds it at the end. */
export function withDraft(drafts: readonly Draft[], d: Draft): Draft[] {
	const i = drafts.findIndex((x) => x.key === d.key);
	return i < 0 ? [...drafts, d] : drafts.map((x, j) => (j === i ? d : x));
}

/** The drafts whose reply is not among entries yet. */
export function unanswered(drafts: readonly Draft[], entries: readonly Entry[]): Draft[] {
	const keys = new Set(entries.flatMap((e) => (e.key ? [e.key] : [])));
	return drafts.filter((d) => !keys.has(d.key));
}

/** A draft as the reply entry it will become, to render as one. */
export function draftEntry(d: Draft): Entry {
	return { id: `draft:${d.key}`, at: d.at, source: 'gordon', kind: 'agent_reply', author: d.author, detail: 'ask', ref: '', body: d.body, key: d.key };
}
