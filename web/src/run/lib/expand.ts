// The reader's "Expand all" choice for a run's conversation: every item
// open and every output, diff and input whole, kept in localStorage.

/** The localStorage key of the reader's choice ("true" expands all). */
export const EXPAND_ALL_STORAGE_KEY = "gordon.run.expandAll";

/** Whether a run's conversation is expanded before the reader chooses. */
export const DEFAULT_EXPAND_ALL = false;

/** The reader's choice in store; the default when unset, unknown or unreadable. */
export function loadExpandAll(store: Storage | undefined): boolean {
  let value: string | null = null;
  try {
    value = store?.getItem(EXPAND_ALL_STORAGE_KEY) ?? null;
  } catch {
    return DEFAULT_EXPAND_ALL;
  }
  if (value === "true" || value === "false") {
    return value === "true";
  }
  return DEFAULT_EXPAND_ALL;
}

/** Keeps expand in store; a store that refuses (full, disabled) keeps it for this view only. */
export function saveExpandAll(store: Storage | undefined, expand: boolean) {
  try {
    store?.setItem(EXPAND_ALL_STORAGE_KEY, String(expand));
  } catch {
    // The choice still applies to the view.
  }
}
