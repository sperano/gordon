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
	const next = step(e.key, rows.indexOf(at as HTMLElement), rows.length);
	if (next === undefined) {
		return false;
	}
	e.preventDefault();
	rows[next].focus();
	rows[next].scrollIntoView?.({ block: 'nearest' });
	return true;
}
