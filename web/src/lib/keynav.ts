// A list's keyboard: the arrow keys (and j/k, Home/End) move the focus
// between its rows' links, Enter on a focused link opens it.
import { isShortcut } from './dialog';

/** The keys that move the focus, by where they move it. */
export const NEXT_KEYS = ['ArrowDown', 'j'] as const;
export const PREV_KEYS = ['ArrowUp', 'k'] as const;
export const FIRST_KEY = 'Home';
export const LAST_KEY = 'End';

/** What marks a row's link as a stop of the list's keyboard. */
export const ROW_LINK = 'a[data-row-link]';

/** The index the key moves to from current (-1: no row focused) among
 * count rows, clamped at the ends; undefined for another key or no rows. */
export function step(key: string, current: number, count: number): number | undefined {
	if (count === 0) {
		return undefined;
	}
	const last = count - 1;
	if ((NEXT_KEYS as readonly string[]).includes(key)) {
		return current < 0 ? 0 : Math.min(current + 1, last);
	}
	if ((PREV_KEYS as readonly string[]).includes(key)) {
		return current < 0 ? last : Math.max(current - 1, 0);
	}
	if (key === FIRST_KEY) {
		return 0;
	}
	if (key === LAST_KEY) {
		return last;
	}
	return undefined;
}

/** The row link last focused in each container, and the rows around it then. */
type Place = { row: HTMLElement; before: HTMLElement[]; after: HTMLElement[] };
const places = new WeakMap<HTMLElement, Place>();

/** Records row, at index among rows, as container's place. */
function keep(container: HTMLElement, rows: HTMLElement[], index: number): void {
	places.set(container, { row: rows[index], before: rows.slice(0, index), after: rows.slice(index + 1) });
}

/** Records the row of container matching selector that e focused, so a
 * refresh removing it keeps the list's place (wire it to focusin). */
export function remember(e: FocusEvent, container: HTMLElement, selector: string): void {
	const rows = [...container.querySelectorAll<HTMLElement>(selector)];
	const index = rows.indexOf(e.target as HTMLElement);
	if (index >= 0) {
		keep(container, rows, index);
	}
}

/** Drops container's place when the focus leaves its row while the row
 * stays on the page (wire it to focusout), so only a row still focused
 * when a refresh removes it is resumed from. A row a refresh removes may
 * lose the focus first, and a focus moving to another row records that
 * row, so both are checked once the current change is done. */
export function forget(container: HTMLElement): void {
	const place = places.get(container);
	if (place === undefined) {
		return;
	}
	queueMicrotask(() => {
		if (place.row.isConnected && places.get(container) === place) {
			places.delete(container);
		}
	});
}

/** The index to step from with nothing focused: -1 (enter at an end)
 * unless the row last focused was removed since, then the index that
 * makes the key land on the nearest row still on the page that followed
 * it (going down) or preceded it (going up), or on the other side when
 * none is left on that one. */
function resumeFrom(key: string, container: HTMLElement, rows: HTMLElement[]): number {
	const place = places.get(container);
	if (place === undefined || rows.includes(place.row)) {
		return -1;
	}
	const after = place.after.map((r) => rows.indexOf(r)).find((i) => i >= 0);
	const before = place.before
		.map((r) => rows.indexOf(r))
		.reverse()
		.find((i) => i >= 0);
	const up = (PREV_KEYS as readonly string[]).includes(key);
	const target = up ? (before ?? after) : (after ?? before);
	if (target === undefined) {
		return -1;
	}
	return up ? target + 1 : target - 1;
}

/** Moves the focus among the elements of container matching selector
 * when e is a navigation key typed on the page or inside container (not
 * in a text control, a dialog or another widget), and says whether it
 * did; a key it handled has its default (scrolling) prevented. */
export function navigate(e: KeyboardEvent, container: HTMLElement, selector: string): boolean {
	if (!isShortcut(e, e.key) || e.shiftKey) {
		return false;
	}
	const at = document.activeElement;
	if (at !== null && at !== document.body && !container.contains(at)) {
		return false;
	}
	const rows = [...container.querySelectorAll<HTMLElement>(selector)];
	const current = rows.indexOf(at as HTMLElement);
	const next = step(e.key, current < 0 ? resumeFrom(e.key, container, rows) : current, rows.length);
	if (next === undefined) {
		return false;
	}
	e.preventDefault();
	rows[next].focus();
	keep(container, rows, next);
	rows[next].scrollIntoView?.({ block: 'nearest' });
	return true;
}
