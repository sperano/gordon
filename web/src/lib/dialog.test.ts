import { describe, expect, it } from 'vitest';
import { focusable, isShortcut, trapTab, typesInto } from './dialog';

function dialog(): HTMLElement {
	const div = document.createElement('div');
	div.innerHTML = '<button id="a">a</button><input id="b" /><button id="c" disabled>c</button><a id="d" href="/x">d</a>';
	document.body.replaceChildren(div);
	return div;
}

function tab(shiftKey = false): KeyboardEvent {
	return new KeyboardEvent('keydown', { key: 'Tab', shiftKey, cancelable: true });
}

describe('trapTab', () => {
	it('lists what Tab reaches, a disabled control left out', () => {
		expect(focusable(dialog()).map((el) => el.id)).toEqual(['a', 'b', 'd']);
	});

	it('wraps from the last control to the first, and back with Shift', () => {
		const div = dialog();
		div.querySelector<HTMLElement>('#d')!.focus();
		const forward = tab();
		trapTab(forward, div);
		expect(forward.defaultPrevented).toBe(true);
		expect(document.activeElement?.id).toBe('a');
		const back = tab(true);
		trapTab(back, div);
		expect(back.defaultPrevented).toBe(true);
		expect(document.activeElement?.id).toBe('d');
	});

	it('leaves a Tab inside the dialog, a handled one and another key alone', () => {
		const div = dialog();
		div.querySelector<HTMLElement>('#a')!.focus();
		const inside = tab();
		trapTab(inside, div);
		expect(inside.defaultPrevented).toBe(false);
		div.querySelector<HTMLElement>('#d')!.focus();
		const handled = tab();
		handled.preventDefault();
		trapTab(handled, div);
		expect(document.activeElement?.id).toBe('d');
		const other = new KeyboardEvent('keydown', { key: 'a', cancelable: true });
		trapTab(other, div);
		expect(other.defaultPrevented).toBe(false);
	});

	it('brings back a focus that left the dialog', () => {
		const div = dialog();
		(document.activeElement as HTMLElement | null)?.blur();
		trapTab(tab(), div);
		expect(document.activeElement?.id).toBe('a');
	});
});

describe('isShortcut', () => {
	function key(target: HTMLElement, init: KeyboardEventInit): KeyboardEvent {
		document.body.replaceChildren(target);
		let seen: KeyboardEvent | undefined;
		target.addEventListener('keydown', (e) => (seen = e), { once: true });
		target.dispatchEvent(new KeyboardEvent('keydown', { bubbles: true, cancelable: true, ...init }));
		return seen!;
	}

	it('is the bare key outside a text control', () => {
		expect(isShortcut(key(document.createElement('div'), { key: 'n' }), 'n')).toBe(true);
		expect(isShortcut(key(document.createElement('button'), { key: 'n' }), 'n')).toBe(true);
		expect(isShortcut(key(document.createElement('div'), { key: 'm' }), 'n')).toBe(false);
	});

	it.each(['input', 'textarea', 'select'])('is text in a %s', (tag) => {
		const el = document.createElement(tag);
		expect(typesInto(el)).toBe(true);
		expect(isShortcut(key(el, { key: 'n' }), 'n')).toBe(false);
	});

	it.each([{ ctrlKey: true }, { metaKey: true }, { altKey: true }])('is not the key with %o', (modifier) => {
		expect(isShortcut(key(document.createElement('div'), { key: 'n', ...modifier }), 'n')).toBe(false);
	});
});
