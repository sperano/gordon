// The reply box's relation picker: # at the start of a word opens it, a
// pick sends the relation at once, and without a pick the # is text.
import { SEARCH_DEBOUNCE_MS } from './newtask';
import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { TASKS } from './newtask.fixture';
import ReplyBox from './ReplyBox.svelte';

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, SEARCH_DEBOUNCE_MS)));
}

function setup(withRelate = true) {
	const onsend = vi.fn();
	const onrelate = vi.fn();
	const relate = {
		search: async (q: string) => TASKS.filter((t) => t.title.toLowerCase().includes(q.toLowerCase())),
		problem: () => undefined,
		onrelate
	};
	render(ReplyBox, {
		project: 'gordon',
		modes: ['ASK', 'DO'],
		pending: [],
		onsend,
		onretry: vi.fn(),
		ondiscard: vi.fn(),
		relate: withRelate ? relate : undefined
	});
	const box = () => screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Message' });
	const picker = () => screen.queryByRole<HTMLInputElement>('searchbox', { name: 'Task to relate' });
	return { onsend, onrelate, box, picker };
}

/** Types text in the box, the caret after it. */
async function type(box: HTMLTextAreaElement, text: string) {
	await fireEvent.input(box, { target: { value: text } });
	box.setSelectionRange(text.length, text.length);
}

/** Presses #; true when the box took the key (nothing would be typed). */
async function hash(box: HTMLTextAreaElement): Promise<boolean> {
	const taken = !(await fireEvent.keyDown(box, { key: '#' }));
	await settle();
	return taken;
}

describe('ReplyBox relation picker', () => {
	it('opens on # at the start of the text or of a word, focus in the search', async () => {
		const { box, picker } = setup();
		expect(await hash(box())).toBe(true);
		expect(document.activeElement).toBe(picker());
		await fireEvent.keyDown(picker()!, { key: 'Escape' });
		await settle();
		await type(box(), 'see ');
		expect(await hash(box())).toBe(true);
		expect(picker()).not.toBeNull();
	});

	it('leaves a # inside a word, with a modifier, or without the picker, to the text', async () => {
		const { box, picker } = setup();
		await type(box(), 'issue');
		expect(await hash(box())).toBe(false);
		await type(box(), '');
		expect(!(await fireEvent.keyDown(box(), { key: '#', ctrlKey: true }))).toBe(false);
		expect(picker()).toBeNull();
		document.body.innerHTML = '';
		const plain = setup(false);
		expect(await hash(plain.box())).toBe(false);
		expect(screen.queryByRole('button', { name: 'Relate a task' })).toBeNull();
	});

	it('sends the relation at once on a task and a kind, and leaves the text as it was', async () => {
		const { onsend, onrelate, box, picker } = setup();
		await type(box(), 'this waits ');
		await hash(box());
		await fireEvent.input(picker()!, { target: { value: 'upload' } });
		await settle();
		await fireEvent.keyDown(picker()!, { key: 'Enter' });
		await settle();
		expect(onrelate).not.toHaveBeenCalled();
		await fireEvent.click(screen.getByRole('button', { name: 'blocked by' }));
		await settle();
		expect(onrelate.mock.calls).toEqual([['BLOCKED_BY', TASKS[1]]]);
		expect(box().value).toBe('this waits ');
		expect(document.activeElement).toBe(box());
		expect(picker()).toBeNull();
		expect(screen.getByText(/^Sent: blocked by #13 Retry the upload\./)).toBeTruthy();
		expect(onsend).not.toHaveBeenCalled();
	});

	it('puts the # and what followed back in the text on Escape, the caret after it', async () => {
		const { onrelate, box, picker } = setup();
		await type(box(), 'see ');
		await hash(box());
		await fireEvent.input(picker()!, { target: { value: '42' } });
		await settle();
		await fireEvent.keyDown(picker()!, { key: 'Escape' });
		await settle();
		expect(box().value).toBe('see #42');
		expect(box().selectionStart).toBe(7);
		expect(document.activeElement).toBe(box());
		expect(onrelate).not.toHaveBeenCalled();
	});

	it('takes a space or a second # after the # as Markdown: back to the text', async () => {
		const { box, picker } = setup();
		await hash(box());
		await fireEvent.input(picker()!, { target: { value: ' ' } });
		await settle();
		expect(box().value).toBe('# ');
		expect(picker()).toBeNull();
		await type(box(), '');
		await hash(box());
		await fireEvent.input(picker()!, { target: { value: '#' } });
		await settle();
		expect(box().value).toBe('##');
	});

	it('never reads the text for tokens: a message with #12 is sent as written, no relation', async () => {
		const { onsend, onrelate, box } = setup();
		await type(box(), 'blocked by #12 ^7');
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		expect(onsend.mock.calls).toEqual([['ASK', 'blocked by #12 ^7']]);
		expect(onrelate).not.toHaveBeenCalled();
	});

	it('opens from the Relate a task button too, and a cancel then adds nothing to the text', async () => {
		const { box, picker } = setup();
		await type(box(), 'hello');
		await fireEvent.click(screen.getByRole('button', { name: 'Relate a task' }));
		await settle();
		expect(document.activeElement).toBe(picker());
		await fireEvent.keyDown(picker()!, { key: 'Escape' });
		await settle();
		expect(box().value).toBe('hello');
	});
});
