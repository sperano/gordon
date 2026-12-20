import { describe, expect, it } from 'vitest';
import type { Fetch } from './api';
import {
	DELETE_TAG_MUTATION,
	normalizeTag,
	SET_TAGS_MUTATION,
	TAGS_QUERY,
	tagsApi,
	tagsOf,
	UPDATE_TAG_MUTATION,
	withoutTag,
	withTag
} from './tags';

/** A fetch answering data, recording each request's body. */
function answering(data: unknown, bodies: unknown[]): Fetch {
	return async (_input, init) => {
		bodies.push(JSON.parse(init.body as string));
		return new Response(JSON.stringify({ data }), { status: 200 });
	};
}

const WEB = { name: 'web', color: '#000001' };
const API = { name: 'api', color: '#000002' };

describe('tagsApi', () => {
	it('lists the tags', async () => {
		const bodies: unknown[] = [];
		const tags = [{ ...API, tasks: 2 }];
		expect(await tagsApi(answering({ tags }, bodies)).list()).toEqual(tags);
		expect(bodies).toEqual([{ query: TAGS_QUERY, variables: {} }]);
	});

	it("sets a task's tags and answers them", async () => {
		const bodies: unknown[] = [];
		const state = { id: '7', tags: [WEB] };
		expect(await tagsApi(answering({ setTags: state }, bodies)).set('7', ['web'])).toEqual(state);
		expect(bodies).toEqual([{ query: SET_TAGS_MUTATION, variables: { id: '7', tags: ['web'] } }]);
	});

	it('renames and recolours a tag', async () => {
		const bodies: unknown[] = [];
		const tag = { name: 'front', color: '#abcdef', tasks: 1 };
		expect(await tagsApi(answering({ updateTag: tag }, bodies)).update('web', 'front', '#abcdef')).toEqual(tag);
		expect(bodies).toEqual([
			{ query: UPDATE_TAG_MUTATION, variables: { name: 'web', newName: 'front', color: '#abcdef' } }
		]);
	});

	it('renames a tag keeping its colour', async () => {
		const bodies: unknown[] = [];
		const tag = { name: 'front', color: '#000001', tasks: 1 };
		expect(await tagsApi(answering({ updateTag: tag }, bodies)).update('web', 'front', null)).toEqual(tag);
		expect(bodies).toEqual([{ query: UPDATE_TAG_MUTATION, variables: { name: 'web', newName: 'front', color: null } }]);
	});

	it('deletes a tag', async () => {
		const bodies: unknown[] = [];
		expect(await tagsApi(answering({ deleteTag: false }, bodies)).remove('web')).toBe(false);
		expect(bodies).toEqual([{ query: DELETE_TAG_MUTATION, variables: { name: 'web' } }]);
	});

	it("fails with the API's error", async () => {
		const fetchFn: Fetch = async () =>
			new Response(JSON.stringify({ errors: [{ message: 'a task carries at most 10 tags' }], data: null }), {
				status: 200
			});
		await expect(tagsApi(fetchFn).set('7', ['a'])).rejects.toThrow('a task carries at most 10 tags');
	});
});

describe('tag helpers', () => {
	it.each([
		['web', 'web'],
		['  Web \t UI ', 'web ui'],
		['   ', '']
	])('trims, lowercases and collapses the white space of %j as Gordon does: %j', (name, want) => {
		expect(normalizeTag(name)).toBe(want);
	});

	it('adds a tag by its normalized name, once', () => {
		expect(withTag([WEB], ' API ')).toEqual(['web', 'api']);
		expect(withTag([WEB], 'WEB')).toEqual(['web']);
		expect(withTag([WEB], '  ')).toEqual(['web']);
	});

	it('takes a tag off', () => {
		expect(withoutTag([API, WEB], 'web')).toEqual(['api']);
		expect(withoutTag([API], 'web')).toEqual(['api']);
	});

	it('collects every tag the tasks carry, once, by name', () => {
		expect(tagsOf([{ tags: [WEB] }, { tags: [API, WEB] }, {}])).toEqual([API, WEB]);
		expect(tagsOf([])).toEqual([]);
	});
});
