// A modal dialog's keyboard: Tab stays inside it, wrapping at its ends.

const FOCUSABLE = 'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled])';

/** What Tab reaches inside container, in order. */
export function focusable(container: HTMLElement): HTMLElement[] {
	return [...container.querySelectorAll<HTMLElement>(FOCUSABLE)].filter((el) => el.tabIndex >= 0);
}

/** Keeps a Tab keydown inside container: from its last control to its
 * first, and back with Shift. A key already handled, or another key, is
 * left alone. */
export function trapTab(e: KeyboardEvent, container: HTMLElement): void {
	if (e.key !== 'Tab' || e.defaultPrevented) {
		return;
	}
	const stops = focusable(container);
	if (stops.length === 0) {
		return;
	}
	const first = stops[0];
	const last = stops[stops.length - 1];
	const at = document.activeElement;
	if (e.shiftKey && (at === first || !container.contains(at))) {
		e.preventDefault();
		last.focus();
	} else if (!e.shiftKey && (at === last || !container.contains(at))) {
		e.preventDefault();
		first.focus();
	}
}

/** Whether a key typed on target is text for it, not a page shortcut. */
export function typesInto(target: EventTarget | null): boolean {
	if (!(target instanceof HTMLElement)) {
		return false;
	}
	return target.isContentEditable || ['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName);
}

/** Whether e is the bare key (no modifier) outside a text control. */
export function isShortcut(e: KeyboardEvent, key: string): boolean {
	return e.key === key && !e.ctrlKey && !e.metaKey && !e.altKey && !e.defaultPrevented && !typesInto(e.target);
}
