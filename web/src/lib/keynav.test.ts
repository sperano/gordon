import { afterEach, describe, expect, it } from 'vitest';
import { navigate, ROW_LINK, step } from './keynav';

describe('step', () => {
	it('moves down with ArrowDown and j, stopping at the last row', () => {
		expect(step('ArrowDown', 0, 3)).toBe(1);
		expect(step('j', 1, 3)).toBe(2);
		expect(step('ArrowDown', 2, 3)).toBe(2);
	});

	it('moves up with ArrowUp and k, stopping at the first row', () => {
		expect(step('ArrowUp', 2, 3)).toBe(1);
		expect(step('k', 1, 3)).toBe(0);
		expect(step('k', 0, 3)).toBe(0);
	});

	it('enters the list at its first row going down and its last going up', () => {
		expect(step('ArrowDown', -1, 3)).toBe(0);
		expect(step('ArrowUp', -1, 3)).toBe(2);
	});

	it('jumps to the ends with Home and End', () => {
		expect(step('Home', 2, 3)).toBe(0);
		expect(step('End', 0, 3)).toBe(2);
	});

	it('ignores other keys and empty lists', () => {
		expect(step('x', 0, 3)).toBeUndefined();
		expect(step('ArrowDown', -1, 0)).toBeUndefined();
	});
});

describe('navigate', () => {
	afterEach(() => {
		document.body.innerHTML = '';
	});

	/** A container of three row links and one other link, in the page. */
	function page(): { container: HTMLElement; rows: HTMLAnchorElement[] } {
		document.body.innerHTML = `
			<input id="outside" />
			<div id="list">
				<a href="/a" data-row-link>A</a>
				<a href="/other">Other</a>
				<a href="/b" data-row-link>B</a>
				<a href="/c" data-row-link>C</a>
				<input id="filter" />
			</div>
			<button id="dialog">Dialog</button>`;
		const container = document.getElementById('list')!;
		return { container, rows: [...container.querySelectorAll<HTMLAnchorElement>(ROW_LINK)] };
	}

	/** Presses key on target and navigates the container with it. */
	function key(container: HTMLElement, target: Element, init: KeyboardEventInit): { moved: boolean; e: KeyboardEvent } {
		let moved = false;
		const e = new KeyboardEvent('keydown', { bubbles: true, cancelable: true, ...init });
		target.addEventListener('keydown', () => (moved = navigate(e, container, ROW_LINK)), { once: true });
		target.dispatchEvent(e);
		return { moved, e };
	}

	it('focuses the first row link from the page body, skipping other links, and prevents the scroll', () => {
		const { container, rows } = page();
		const { moved, e } = key(container, document.body, { key: 'ArrowDown' });
		expect(moved).toBe(true);
		expect(e.defaultPrevented).toBe(true);
		expect(document.activeElement).toBe(rows[0]);
		key(container, rows[0], { key: 'j' });
		expect(document.activeElement).toBe(rows[1]);
		key(container, rows[1], { key: 'End' });
		expect(document.activeElement).toBe(rows[2]);
		key(container, rows[2], { key: 'k' });
		expect(document.activeElement).toBe(rows[1]);
	});

	it('leaves a key typed in a text control, with a modifier or with Shift alone', () => {
		const { container } = page();
		const filter = document.getElementById('filter')!;
		filter.focus();
		expect(key(container, filter, { key: 'j' }).moved).toBe(false);
		expect(document.activeElement).toBe(filter);
		document.body.focus();
		filter.blur();
		for (const modifier of [{ ctrlKey: true }, { metaKey: true }, { altKey: true }, { shiftKey: true }]) {
			const { moved, e } = key(container, document.body, { key: 'ArrowDown', ...modifier });
			expect(moved).toBe(false);
			expect(e.defaultPrevented).toBe(false);
		}
		expect(document.activeElement).toBe(document.body);
	});

	it('leaves a key while the focus is outside the container, as in a dialog', () => {
		const { container } = page();
		const dialog = document.getElementById('dialog')!;
		dialog.focus();
		const { moved, e } = key(container, dialog, { key: 'ArrowDown' });
		expect(moved).toBe(false);
		expect(e.defaultPrevented).toBe(false);
		expect(document.activeElement).toBe(dialog);
	});

	it('leaves a key another handler already took', () => {
		const { container } = page();
		const e = new KeyboardEvent('keydown', { cancelable: true, key: 'ArrowDown' });
		e.preventDefault();
		expect(navigate(e, container, ROW_LINK)).toBe(false);
		expect(document.activeElement).toBe(document.body);
	});

	it('leaves a key when the container has no row link', () => {
		document.body.innerHTML = '<div id="list"><a href="/x">X</a></div>';
		const container = document.getElementById('list')!;
		expect(key(container, document.body, { key: 'ArrowDown' }).moved).toBe(false);
	});
});
