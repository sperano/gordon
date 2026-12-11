// A build's output on the builds page: the stream Gordon stored from the
// pods of the build's Kelos Task (the buildOutput query) and its events
// (runEvents), read again while the build's Task runs.
import { graphql, type Fetch } from './api';
import { decodeHeader, StoredRun, type RunStreamData, type StoredRunView } from '../run/lib/stored';
import type { RunEventPage } from './thread';

/** How often an open, unfinished build output is read again. */
export const OUTPUT_POLL_MS = 3000;

export const BUILD_OUTPUT_QUERY = `query BuildOutput($name: String!) {
  buildOutput(taskName: $name) { taskUid runName run attempts events dropped sourceDropped ended createdAt updatedAt }
}`;

/** Reads the stored stream of build Task name: null while Gordon holds none. */
export async function loadBuildOutput(fetchFn: Fetch, name: string): Promise<RunStreamData | null> {
	return (await graphql<{ buildOutput: RunStreamData | null }>(fetchFn, BUILD_OUTPUT_QUERY, { name })).buildOutput;
}

/** What the output reads through: the stream by Task name, a page of its events by Task UID. */
export interface OutputReaders {
	stream: (name: string) => Promise<RunStreamData | null>;
	events: (uid: string, after: number) => Promise<RunEventPage>;
}

/** The output as last read: none stored yet, or the run's view. */
export type OutputState = { kind: 'none' } | { kind: 'run'; view: StoredRunView; done: boolean };

/**
 * One build Task's output as the page holds it. Each read takes the
 * stream's header again, then every event stored after the last one held;
 * a Task UID that changed (a Task of that name made again) starts over.
 */
export class BuildOutput {
	private run: StoredRun | undefined;

	constructor(
		private readonly name: string,
		private readonly read: OutputReaders
	) {}

	async refresh(): Promise<OutputState> {
		const data = await this.read.stream(this.name);
		if (data === null) {
			this.run = undefined;
			return { kind: 'none' };
		}
		if (this.run === undefined || this.run.view().header.taskUid !== data.taskUid) {
			this.run = new StoredRun(decodeHeader(data));
		} else {
			this.run.setHeader(decodeHeader(data));
		}
		const run = this.run;
		for (let more = true; more; ) {
			const page = await this.read.events(data.taskUid, run.position);
			for (const e of page.events) {
				run.add(Number(e.pos), e.event);
			}
			more = page.next !== null && page.events.length > 0;
		}
		return { kind: 'run', view: run.view(), done: data.ended !== '' };
	}
}
