// A Storage for the tests: a Map behind the Storage interface.

/** A Storage over a Map; throwing makes every read and write throw. */
export function memoryStore(entries: Record<string, string> = {}, throwing = false): Storage {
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
