import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import type { MessageMode } from './commands';
import type { Tracked } from './outbox.svelte';
import ReplyBox from './ReplyBox.svelte';

function item(over: Partial<Tracked> = {}): Tracked {
	return {
		key: 'k1',
		slot: 'message',
		label: 'do',
		text: 'wrap the call',
		state: 'sending',
		duplicate: false,
		send: async () => ({ task: '1', command: 'do', duplicate: false }),
		outcome: { state: 'waiting' },
		...over
	};
}

function setup(modes: MessageMode[] = ['ASK', 'DO'], pending: Tracked[] = []) {
	const onsend = vi.fn();
	const onretry = vi.fn();
	const ondiscard = vi.fn();
	render(ReplyBox, { project: 'gordon', modes, pending, onsend, onretry, ondiscard });
	const box = () => screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Message' });
	const radio = (name: string) => screen.getByRole<HTMLInputElement>('radio', { name });
	return { onsend, onretry, ondiscard, box, radio };
}

describe('ReplyBox', () => {
	it('defaults to ask and sends the text, then clears the box', async () => {
		const { onsend, box, radio } = setup();
		expect(radio('ask').checked).toBe(true);
		expect(radio('do').checked).toBe(false);
		await fireEvent.input(box(), { target: { value: 'why this?' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		expect(onsend.mock.calls).toEqual([['ASK', 'why this?']]);
		expect(box().value).toBe('');
	});

	it('sends as do once do is chosen', async () => {
		const { onsend, box, radio } = setup();
		await fireEvent.click(radio('do'));
		await fireEvent.input(box(), { target: { value: 'wrap the call' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		expect(onsend.mock.calls).toEqual([['DO', 'wrap the call']]);
	});

	it('sends on Ctrl+Enter and Cmd+Enter, and a plain Enter is a new line', async () => {
		const { onsend, box } = setup();
		await fireEvent.input(box(), { target: { value: 'one' } });
		await fireEvent.keyDown(box(), { key: 'Enter' });
		expect(onsend).not.toHaveBeenCalled();
		await fireEvent.keyDown(box(), { key: 'Enter', ctrlKey: true });
		await fireEvent.input(box(), { target: { value: 'two' } });
		await fireEvent.keyDown(box(), { key: 'Enter', metaKey: true });
		expect(onsend.mock.calls).toEqual([
			['ASK', 'one'],
			['ASK', 'two']
		]);
	});

	it('does not send a blank message, and says so', async () => {
		const { onsend, box } = setup();
		await fireEvent.input(box(), { target: { value: '  ' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		expect(onsend).not.toHaveBeenCalled();
		expect(screen.getByRole('alert').textContent).toBe('Write a message first.');
		await fireEvent.input(box(), { target: { value: 'x' } });
		expect(screen.queryByRole('alert')).toBeNull();
	});

	it('turns ask off, with the reason, where the project has no ask lane: do is the mode', async () => {
		const { onsend, box, radio } = setup(['DO']);
		expect(radio('ask').disabled).toBe(true);
		expect(radio('do').checked).toBe(true);
		expect(screen.getByText('Project gordon has no ask lane, so ask is off.')).toBeTruthy();
		await fireEvent.input(box(), { target: { value: 'go' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		expect(onsend.mock.calls).toEqual([['DO', 'go']]);
	});

	it('shows no box, and why, for a task of a project Gordon does not route', () => {
		setup([]);
		expect(screen.queryByRole('textbox')).toBeNull();
		expect(screen.getByRole('note').textContent).toContain("project gordon is not in Gordon's routing configuration");
	});

	it('lists a message being sent, then waiting to be recorded', () => {
		setup(['ASK', 'DO'], [item(), item({ key: 'k2', label: 'ask', text: 'why?', state: 'stored' })]);
		const rows = within(screen.getByRole('list', { name: 'Messages being sent' })).getAllByRole('listitem');
		expect(rows.map((r) => r.textContent?.replace(/\s+/g, ' ').trim())).toEqual([
			'do wrap the call sending…',
			'ask why? sent · waiting for Gordon to record it'
		]);
	});

	it('offers a failed message again under its key, or back in the box for editing', async () => {
		const { onretry, ondiscard, box } = setup(['ASK', 'DO'], [item({ state: 'failed', error: 'Gordon is unreachable' })]);
		expect(screen.getByRole('alert').textContent).toBe('not sent: Gordon is unreachable');
		await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
		expect(onretry.mock.calls).toEqual([['k1']]);
		await fireEvent.click(screen.getByRole('button', { name: 'Edit' }));
		expect(ondiscard.mock.calls).toEqual([['k1']]);
		expect(box().value).toBe('wrap the call');
	});

	it('keeps what is being written when a failed message is given up', async () => {
		const { box } = setup(['ASK', 'DO'], [item({ state: 'failed', error: 'x' })]);
		await fireEvent.input(box(), { target: { value: 'something new' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Edit' }));
		expect(box().value).toBe('something new');
	});
});
