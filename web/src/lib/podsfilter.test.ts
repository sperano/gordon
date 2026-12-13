import { describe, expect, it } from 'vitest';
import { pod } from './pods.fixture';
import {
	IMAGE_PULLER_APP,
	isImagePuller,
	loadShowImagePuller,
	saveShowImagePuller,
	SHOW_IMAGE_PULLER_STORAGE_KEY,
	shownPods
} from './podsfilter';

const run = pod();
const puller = pod({
	name: 'kelos-agent-image-puller-abcde',
	kind: 'OTHER',
	description: IMAGE_PULLER_APP
});
const other = pod({ name: 'watcher-0', kind: 'OTHER', description: 'watcher' });

/** A Storage over a Map; throwing makes every access throw. */
function memoryStore(entries: Record<string, string> = {}, throwing = false): Storage {
	const m = new Map(Object.entries(entries));
	const guard = () => {
		if (throwing) {
			throw new Error('storage disabled');
		}
	};
	return {
		get length() {
			return m.size;
		},
		clear: () => m.clear(),
		key: (i) => [...m.keys()][i] ?? null,
		getItem: (k) => (guard(), m.get(k) ?? null),
		setItem: (k, v) => (guard(), void m.set(k, v)),
		removeItem: (k) => void m.delete(k)
	};
}

describe('isImagePuller', () => {
	it('is the other pods named after the image puller app', () => {
		expect(isImagePuller(puller)).toBe(true);
		expect(isImagePuller(other)).toBe(false);
		expect(isImagePuller(pod({ kind: 'RUN', description: IMAGE_PULLER_APP }))).toBe(false);
	});
});

describe('shownPods', () => {
	it('leaves the puller out unless shown', () => {
		expect(shownPods([run, puller, other], false)).toEqual([run, other]);
		expect(shownPods([run, puller, other], true)).toEqual([run, puller, other]);
	});
});

describe('loadShowImagePuller', () => {
	it.each<[string, Storage | undefined, boolean]>([
		['no store', undefined, false],
		['an unset key', memoryStore(), false],
		['true', memoryStore({ [SHOW_IMAGE_PULLER_STORAGE_KEY]: 'true' }), true],
		['false', memoryStore({ [SHOW_IMAGE_PULLER_STORAGE_KEY]: 'false' }), false],
		['an unknown value', memoryStore({ [SHOW_IMAGE_PULLER_STORAGE_KEY]: 'yes' }), false],
		['a store that throws', memoryStore({ [SHOW_IMAGE_PULLER_STORAGE_KEY]: 'true' }, true), false]
	])('reads %s', (_, store, want) => {
		expect(loadShowImagePuller(store)).toBe(want);
	});
});

describe('saveShowImagePuller', () => {
	it('keeps the choice for the next read', () => {
		const store = memoryStore();
		saveShowImagePuller(store, true);
		expect(store.getItem(SHOW_IMAGE_PULLER_STORAGE_KEY)).toBe('true');
		saveShowImagePuller(store, false);
		expect(store.getItem(SHOW_IMAGE_PULLER_STORAGE_KEY)).toBe('false');
	});

	it('ignores a store that refuses', () => {
		expect(() => saveShowImagePuller(memoryStore({}, true), true)).not.toThrow();
	});
});
