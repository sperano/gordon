// The owner's tags (the tags query and the setTags, updateTag and
// deleteTag mutations): names that group tasks across projects, each
// drawn in its colour. Gordon holds them alone; nothing routes on them.
import { graphql, type Fetch } from './api';
import type { TaskSummary } from './thread';

/** A tag as a task carries it. */
export interface TaskTag {
	name: string;
	/** A lowercase #rrggbb. */
	color: string;
}

/** One of the owner's tags, with how many tasks carry it. */
export interface Tag extends TaskTag {
	tasks: number;
}

/** A settings row's refused save or deletion: the tag it named and why. */
export interface Refusal {
	tag: string;
	error: string;
}

/** The fields of a tag a task reads. */
export const TASK_TAG_FIELDS = 'tags { name color }';

/** The most tags one task carries (the API's bound). */
export const MAX_TASK_TAGS = 10;

export const TAGS_QUERY = `query Tags { tags { name color tasks } }`;

export const SET_TAGS_MUTATION = `mutation SetTags($id: ID!, $tags: [String!]!) {
  setTags(id: $id, tags: $tags) { id ${TASK_TAG_FIELDS} }
}`;

export const UPDATE_TAG_MUTATION = `mutation UpdateTag($name: String!, $newName: String!, $color: String) {
  updateTag(name: $name, newName: $newName, color: $color) { name color tasks }
}`;

export const DELETE_TAG_MUTATION = `mutation DeleteTag($name: String!) { deleteTag(name: $name) }`;

/** A task's tags, as setTags answers them. */
export type TagsState = Pick<TaskSummary, 'id'> & { tags: TaskTag[] };

export interface TagsApi {
	/** Every tag, by name. */
	list(): Promise<Tag[]>;
	/** Replaces task id's tags. */
	set(id: string, tags: string[]): Promise<TagsState>;
	/** Renames and recolours tag name; a null colour keeps the stored one. */
	update(name: string, newName: string, color: string | null): Promise<Tag>;
	/** Deletes tag name; false when there was none. */
	remove(name: string): Promise<boolean>;
}

/** The tags API over fetchFn. */
export function tagsApi(fetchFn: Fetch): TagsApi {
	return {
		list: async () => (await graphql<{ tags: Tag[] }>(fetchFn, TAGS_QUERY)).tags,
		set: async (id, tags) =>
			(await graphql<{ setTags: TagsState }>(fetchFn, SET_TAGS_MUTATION, { id, tags })).setTags,
		update: async (name, newName, color) =>
			(await graphql<{ updateTag: Tag }>(fetchFn, UPDATE_TAG_MUTATION, { name, newName, color })).updateTag,
		remove: async (name) => (await graphql<{ deleteTag: boolean }>(fetchFn, DELETE_TAG_MUTATION, { name })).deleteTag
	};
}

/** name about as Gordon stores it: trimmed, lowercase, each run of white space one space (JavaScript's
 * lowercasing and white space differ from Go's for a few characters; the server's name is the stored one). */
export function normalizeTag(name: string): string {
	return name.trim().split(/\s+/).join(' ').toLowerCase();
}

/** The names of tags with name added (normalized; unchanged when blank or already there). */
export function withTag(tags: TaskTag[], name: string): string[] {
	const names = tags.map((t) => t.name);
	const n = normalizeTag(name);
	return n === '' || names.includes(n) ? names : [...names, n];
}

/** The names of tags without name. */
export function withoutTag(tags: TaskTag[], name: string): string[] {
	return tags.map((t) => t.name).filter((n) => n !== name);
}

/** Every tag the tasks carry, once, by name. */
export function tagsOf(tasks: Pick<TaskSummary, 'tags'>[]): TaskTag[] {
	const byName = new Map<string, TaskTag>();
	for (const t of tasks) {
		for (const tag of t.tags ?? []) {
			byName.set(tag.name, tag);
		}
	}
	return [...byName.values()].sort((a, b) => a.name.localeCompare(b.name));
}
