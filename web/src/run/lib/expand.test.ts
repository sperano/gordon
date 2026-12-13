import { describe, expect, it } from 'vitest';
import { EXPAND_ALL_STORAGE_KEY, loadExpandAll, saveExpandAll } from './expand';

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
    removeItem: (k) => void m.delete(k),
  };
}

describe('loadExpandAll', () => {
  it.each<[string, Storage | undefined, boolean]>([
    ['no store', undefined, false],
    ['an unset key', memoryStore(), false],
    ['true', memoryStore({ [EXPAND_ALL_STORAGE_KEY]: 'true' }), true],
    ['false', memoryStore({ [EXPAND_ALL_STORAGE_KEY]: 'false' }), false],
    ['an unknown value', memoryStore({ [EXPAND_ALL_STORAGE_KEY]: 'yes' }), false],
    ['a store that throws', memoryStore({ [EXPAND_ALL_STORAGE_KEY]: 'true' }, true), false],
  ])('reads %s', (_, store, want) => {
    expect(loadExpandAll(store)).toBe(want);
  });
});

describe('saveExpandAll', () => {
  it('keeps the choice for the next read', () => {
    const store = memoryStore();
    saveExpandAll(store, true);
    expect(store.getItem(EXPAND_ALL_STORAGE_KEY)).toBe('true');
    saveExpandAll(store, false);
    expect(store.getItem(EXPAND_ALL_STORAGE_KEY)).toBe('false');
  });

  it('ignores a store that refuses', () => {
    expect(() => saveExpandAll(memoryStore({}, true), true)).not.toThrow();
  });
});
