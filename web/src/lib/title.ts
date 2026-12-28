// The owner's edit of a task's title (the editTitle mutation): one line,
// written at once.
import { graphql, type Fetch } from './api';
import { byteLength } from './commands';
import type { TaskSummary } from './thread';

/** The API's bound on a title, in bytes (event.MaxSubtaskTitle). */
export const MAX_TITLE_BYTES = 250;

export const EDIT_TITLE_MUTATION = `mutation EditTitle($id: ID!, $title: String!) {
  editTitle(id: $id, title: $title) { id title }
}`;

/** A task's title, as the mutation answers it. */
export type TitleState = Pick<TaskSummary, 'id' | 'title'>;

export interface TitleApi {
	/** Sets task id's title. */
	edit(id: string, title: string): Promise<TitleState>;
}

/** The title API over fetchFn. */
export function titleApi(fetchFn: Fetch): TitleApi {
	return {
		edit: async (id, title) =>
			(await graphql<{ editTitle: TitleState }>(fetchFn, EDIT_TITLE_MUTATION, { id, title })).editTitle
	};
}

/** Why the editor's title is not sent (the API refuses it), or undefined when it may be: it is trimmed first. */
export function titleProblem(title: string): string | undefined {
	const trimmed = title.trim();
	if (trimmed === '') {
		return 'A title is required.';
	}
	if (byteLength(trimmed) > MAX_TITLE_BYTES) {
		return `The title is over ${MAX_TITLE_BYTES} bytes.`;
	}
	return undefined;
}
