// What became of a task the new-task form or the quick-add line stored,
// and the key it is stored under. The worker decides a createTask after
// it is stored and may refuse it (a setting changed since the form's
// check), or fail to create it: the form reads createTaskOutcome until
// the task is created or it says why not. A key is bound to the project
// it was first sent for, as createTask's delivery key is: the same key in
// another project would be another task.
import { refusedForSure } from './api';
import { notDoneText, type Outcome } from './commands';
import { createdMessage, sentThen, type Send } from './newtask';

/** How often the form asks what became of the task it stored. */
export const CREATE_POLL_MS = 2_000;
/** How long it keeps asking: past it, the board says the rest. */
export const CREATE_POLL_LIMIT_MS = 2 * 60_000;

/** How long the notice of a task Gordon created stays: the board shows the task from then on. */
export const CREATED_NOTICE_MS = 5_000;

/** An outcome as the form shows it: unknown once it stopped asking without one. */
export type Watched = Outcome | { state: 'unknown' };

/**
 * Asks read every pollMs until the outcome is decided (not waiting), and
 * gives each decided one, or unknown once limitMs passed, to onoutcome;
 * a failed read is asked again at the next tick, and a tick while a read
 * is unanswered asks nothing. Returns what stops it.
 */
export function watchCreate(read: () => Promise<Outcome>, onoutcome: (o: Watched) => void, pollMs = CREATE_POLL_MS, limitMs = CREATE_POLL_LIMIT_MS): () => void {
	const until = Date.now() + limitMs;
	let stopped = false;
	let asking = false;
	const stop = () => {
		stopped = true;
		clearInterval(timer);
	};
	const timer = setInterval(() => {
		if (Date.now() >= until) {
			stop();
			onoutcome({ state: 'unknown' });
			return;
		}
		if (asking) {
			return;
		}
		asking = true;
		read().then(
			(o) => {
				asking = false;
				if (!stopped && o.state !== 'waiting') {
					stop();
					onoutcome(o);
				}
			},
			() => {
				asking = false;
				// Asked again at the next tick.
			}
		);
	}, pollMs);
	return stop;
}

/** Whether the notice of a task with outcome o clears itself after CREATED_NOTICE_MS: only once
 * Gordon created it; a refusal, a failure or no answer stays until the owner acts on it. */
export function fades(o: Watched): boolean {
	return o.state === 'recorded';
}

/** The Gordon id of the task an outcome says was created; null while it names none. */
export function createdTask(o: Watched): string | null {
	return o.state === 'recorded' && o.task !== undefined ? o.task : null;
}

/** What a form does once the outcome o of the task it stored is known: open the task's page, or
 * keep its draft on screen (clear: false) or clear it. A form that opens the page kept the draft
 * while it waited: it clears it once the task is or may be created (no id, or Gordon did not say),
 * since saving it again would create it twice, and keeps it to edit once it was not. A form that
 * does not open the page cleared it when it stored the task. */
export type AfterOutcome = { open: string } | { clear: boolean };

export function afterOutcome(opens: boolean, o: Watched): AfterOutcome {
	const id = createdTask(o);
	if (opens && id !== null) {
		return { open: id };
	}
	return { clear: opens && (o.state === 'recorded' || o.state === 'unknown') };
}

/** A stored task as its notice tells it; opens: its page opens once Gordon created it. */
export interface StoredTask {
	title: string;
	project: string;
	send: Send;
	duplicate: boolean;
	outcome: Watched;
	opens?: boolean;
}

/** What the notice of a stored task says, and whether it says it was not created. */
export function storedNotice(s: StoredTask): { text: string; notCreated: boolean } {
	const then = sentThen(s.send);
	const o = s.outcome;
	switch (o.state) {
		case 'waiting':
			return s.opens && !s.duplicate
				? { text: `Creating “${s.title}” in ${s.project}…`, notCreated: false }
				: { text: createdMessage(s.title, s.project, s.send, s.duplicate), notCreated: false };
		case 'recorded':
			return s.duplicate
				? { text: `Gordon already had “${s.title}” from an earlier attempt, and created it in ${s.project}.`, notCreated: false }
				: { text: `“${s.title}” was created in ${s.project}: ${then}.`, notCreated: false };
		case 'refused':
		case 'failed':
			return { text: `“${s.title}” was not created in ${s.project}: ${notDoneText(o)}.`, notCreated: true };
		case 'unknown':
			return {
				text: `“${s.title}” is on its way to ${s.project}, but Gordon has not said yet whether it created it: look on the board.`,
				notCreated: false
			};
	}
}

/** The key a form holds for its task until it is stored: the project and send kind it was sent
 * for, and whether an attempt failed in a way that may have stored it all the same. */
export interface HeldKey {
	key: string;
	project: string;
	send: Send;
	uncertain: boolean;
}

/** What a save does with the held key: send under it, or first ask the owner, because an earlier
 * attempt may be stored in another project or under another send kind. */
export type KeyStep = { send: HeldKey } | { confirm: string };

/**
 * The key to save the task in project under for send: the held one for the
 * same project and send kind; a new one when there is none, when the
 * earlier attempt was refused for sure, or once the owner confirmed; else a
 * confirmation, naming the project the earlier attempt may be stored in. A
 * different send kind never reuses the held key: the server decides a
 * createTask once per key, so resending it under another kind would only
 * replay the first attempt's kind, not the one the owner just asked for.
 */
export function keyFor(held: HeldKey | undefined, project: string, send: Send, newKey: () => string, confirmed: boolean): KeyStep {
	if (held && held.project === project && held.send === send) {
		return { send: held };
	}
	if (held && held.uncertain && !confirmed) {
		return { confirm: held.project };
	}
	return { send: { key: newKey(), project, send, uncertain: false } };
}

/** The held key after a failed save: uncertain once any attempt failed in a way that may have stored it. */
export function afterFailure(held: HeldKey, e: unknown): HeldKey {
	return { ...held, uncertain: held.uncertain || !refusedForSure(e) };
}

/** What the confirmation says before a save in another project than an uncertain earlier attempt's. */
export function confirmText(from: string, to: string): string {
	return `The earlier attempt may have been stored in ${from}: saving in ${to} could create the task twice. Look on ${from}'s board first.`;
}
