// Reading a board (the board page's, the list page's): the last answer
// and error, a read at a time, and following a change the page made
// until the board shows it (the worker applies it after it is stored).
import { boardShows, FOLLOW_MS, FOLLOW_READS, taskCount, type Board, type BoardPage } from './board';

/** A change the page made that the board has not shown yet: shown
 * once settled holds, given up after left more reads. */
interface Follow {
	settled: (b: Board) => boolean;
	left: number;
}

export interface BoardReaderOptions {
	/** Reads the board. */
	load: () => Promise<BoardPage>;
	/** The clock the ages are measured against, read at each read. */
	now: () => number;
	/** What a failed read says it could not read ("the board"). */
	what: string;
	/** How often it reads while a change it made has not shown yet. */
	followMs?: number;
	/** How many such reads it makes before leaving the change to the page's periodic read. */
	followReads?: number;
}

export class BoardReader {
	page: BoardPage | undefined = $state.raw();
	error: string | undefined = $state();
	/** When the last read ended (now()), for the ages. */
	readAt = $state(0);

	private readonly opts: Required<BoardReaderOptions>;
	private reading: Promise<void> | undefined;
	private readAgain = false;
	private follows: Follow[] = [];
	private followTimer: ReturnType<typeof setInterval> | undefined;
	/** Set once stopped: a follow resuming after that starts no timer. */
	private gone = false;

	constructor(opts: BoardReaderOptions) {
		this.opts = { followMs: FOLLOW_MS, followReads: FOLLOW_READS, ...opts };
	}

	/** Reads the board. While a read is under way, a periodic read is
	 * skipped, but one that must see a change made since (again) runs
	 * once more after it, and both settle with the last read. A failed
	 * read keeps the last answer on screen under the error. */
	refresh(again = false): Promise<void> {
		if (this.reading) {
			this.readAgain ||= again;
			return this.reading;
		}
		this.reading = this.readUntilCurrent();
		return this.reading;
	}

	private async readUntilCurrent() {
		do {
			this.readAgain = false;
			try {
				this.page = await this.opts.load();
				this.error = undefined;
			} catch (e) {
				this.error = `Could not read ${this.opts.what}: ${errorMessage(e)}`;
			} finally {
				this.readAt = this.opts.now();
			}
		} while (this.readAgain);
		this.reading = undefined;
	}

	/** Reads the board now and, until it shows the change settled
	 * describes, every followMs for at most followReads reads. */
	async follow(settled: (b: Board) => boolean) {
		if (this.gone) {
			return;
		}
		await this.refresh(true);
		if (this.gone || (this.page && settled(this.page.board))) {
			return;
		}
		this.follows.push({ settled, left: this.opts.followReads });
		this.followTimer ??= setInterval(() => this.followTick(), this.opts.followMs);
	}

	/** A hidden tab skips the read but still counts the tick, so a
	 * follow ends within followReads ticks; showing the tab reads it.
	 * Only the follows there when the tick began count it: one added
	 * while its read was under way keeps all its reads. */
	private async followTick() {
		const ticked = new Set(this.follows);
		if (document.visibilityState !== 'hidden') {
			await this.refresh(true);
		}
		const board = this.page?.board;
		this.follows = this.follows.filter((f) => !ticked.has(f) || (--f.left > 0 && !(board && f.settled(board))));
		if (this.follows.length === 0) {
			this.stopFollowing();
		}
	}

	private stopFollowing() {
		clearInterval(this.followTimer);
		this.followTimer = undefined;
		this.follows = [];
	}

	/** A task was stored for creation in taskProject: when the board of
	 * boardProject shows that project (not archived, on every project's), it reads until one more task is on it. */
	created(boardProject: string | null, taskProject: string) {
		if (!boardShows(boardProject, taskProject, this.page?.projects ?? [])) {
			return;
		}
		const before = this.page ? taskCount(this.page.board) : undefined;
		void this.follow((b) => before === undefined || taskCount(b) > before);
	}

	/** Whether stop was called: the page is gone. */
	get stopped(): boolean {
		return this.gone;
	}

	/** Ends the follows; the page is gone. */
	stop() {
		this.gone = true;
		this.stopFollowing();
	}
}

export function errorMessage(e: unknown): string {
	return e instanceof Error ? e.message : String(e);
}
