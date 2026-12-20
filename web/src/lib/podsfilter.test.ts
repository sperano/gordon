import { describe, expect, it } from 'vitest';
import { pod } from './pods.fixture';
import { IMAGE_PULLER, isAppPod, loadShow, loadShown, saveShow, shownPods, TRIAGE_WATCHER } from './podsfilter';

const run = pod();
const puller = pod({
	name: 'kelos-agent-image-puller-abcde',
	kind: 'OTHER',
	description: 'kelos-agent-image-puller'
});
const pullerAmd64 = pod({
	name: 'kelos-agent-image-puller-amd64-fghij',
	kind: 'OTHER',
	description: 'kelos-agent-image-puller-amd64'
});
const watcher = pod({
	name: 'cluster-triage-watcher-6d4f-abcde',
	kind: 'OTHER',
	description: 'cluster-triage-watcher'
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

describe('isAppPod', () => {
	it('is the other pods named after the app', () => {
		expect(isAppPod(puller, IMAGE_PULLER)).toBe(true);
		expect(isAppPod(watcher, TRIAGE_WATCHER)).toBe(true);
		expect(isAppPod(pullerAmd64, IMAGE_PULLER)).toBe(true);
		expect(isAppPod(pullerAmd64, TRIAGE_WATCHER)).toBe(false);
		expect(isAppPod(watcher, IMAGE_PULLER)).toBe(false);
		expect(isAppPod(pod({ kind: 'OTHER', description: 'kelos-agent-image-puller-arm64' }), IMAGE_PULLER)).toBe(false);
		expect(isAppPod(pod({ kind: 'RUN', description: 'kelos-agent-image-puller-amd64' }), IMAGE_PULLER)).toBe(false);
		expect(isAppPod(other, TRIAGE_WATCHER)).toBe(false);
		expect(isAppPod(pod({ kind: 'RUN', description: 'kelos-agent-image-puller' }), IMAGE_PULLER)).toBe(false);
		expect(isAppPod(pod({ kind: 'SESSION', description: 'cluster-triage-watcher' }), TRIAGE_WATCHER)).toBe(false);
	});
});

describe('shownPods', () => {
	const all = [run, puller, pullerAmd64, watcher, other];
	it.each<[string, string[], typeof all]>([
		['neither', [], [run, other]],
		['the pullers', ['kelos-agent-image-puller'], [run, puller, pullerAmd64, other]],
		['the watcher', ['cluster-triage-watcher'], [run, watcher, other]],
		['both', ['kelos-agent-image-puller', 'cluster-triage-watcher'], all]
	])('leaves out the hidden apps when showing %s', (_, show, want) => {
		expect(shownPods(all, new Set(show))).toEqual(want);
	});
});

describe('loadShow', () => {
	it.each<[string, Storage | undefined, boolean]>([
		['no store', undefined, false],
		['an unset key', memoryStore(), false],
		['true', memoryStore({ [TRIAGE_WATCHER.storageKey]: 'true' }), true],
		['false', memoryStore({ [TRIAGE_WATCHER.storageKey]: 'false' }), false],
		['an unknown value', memoryStore({ [TRIAGE_WATCHER.storageKey]: 'yes' }), false],
		["another app's key", memoryStore({ [IMAGE_PULLER.storageKey]: 'true' }), false],
		['a store that throws', memoryStore({ [TRIAGE_WATCHER.storageKey]: 'true' }, true), false]
	])('reads %s', (_, store, want) => {
		expect(loadShow(store, TRIAGE_WATCHER)).toBe(want);
	});

	it("keeps the image puller's existing key", () => {
		expect(IMAGE_PULLER.storageKey).toBe('gordon.pods.showImagePuller');
		expect(TRIAGE_WATCHER.storageKey).toBe('gordon.pods.showTriageWatcher');
	});
});

describe('loadShown', () => {
	it('names each app the store shows', () => {
		expect([...loadShown(undefined)]).toEqual([]);
		expect([...loadShown(memoryStore({ [TRIAGE_WATCHER.storageKey]: 'true' }))]).toEqual(['cluster-triage-watcher']);
		expect([
			...loadShown(
				memoryStore({
					[IMAGE_PULLER.storageKey]: 'true',
					[TRIAGE_WATCHER.storageKey]: 'true'
				})
			)
		]).toEqual(['kelos-agent-image-puller', 'cluster-triage-watcher']);
	});
});

describe('saveShow', () => {
	it("keeps the choice for the next read, under the app's key", () => {
		const store = memoryStore();
		saveShow(store, TRIAGE_WATCHER, true);
		expect(store.getItem(TRIAGE_WATCHER.storageKey)).toBe('true');
		expect(store.getItem(IMAGE_PULLER.storageKey)).toBeNull();
		saveShow(store, TRIAGE_WATCHER, false);
		expect(store.getItem(TRIAGE_WATCHER.storageKey)).toBe('false');
	});

	it('ignores a store that refuses', () => {
		expect(() => saveShow(memoryStore({}, true), IMAGE_PULLER, true)).not.toThrow();
	});
});
