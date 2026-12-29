import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { DO_HINTS, NOTE_HINT, UNKNOWN_OUTCOME_TEXT, type MessageMode } from './commands';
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
		inThread: false,
		...over
	};
}

function setup(modes: MessageMode[] = ['ASK', 'DO'], pending: Tracked[] = [], doHint?: string) {
	const onsend = vi.fn();
	const onretry = vi.fn();
	const ondiscard = vi.fn();
	render(ReplyBox, { project: 'gordon', modes, pending, onsend, onretry, ondiscard, doHint });
	const box = () => screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Message' });
	const radio = (name: string) => screen.getByRole<HTMLInputElement>('radio', { name });
	return { onsend, onretry, ondiscard, box, radio };
}

describe('ReplyBox', () => {
	it('defaults to ask and sends the text, then clears the box', async () => {
		const { onsend, box, radio } = setup();
		expect(radio('chat').checked).toBe(true);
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

	it('sends as a note once note is chosen, and says it starts nothing and agents read it', async () => {
		const { onsend, box, radio } = setup(['ASK', 'DO', 'NOTE']);
		expect(radio('note').checked).toBe(false);
		await fireEvent.click(radio('note'));
		expect(NOTE_HINT).toBe('Note: recorded in the thread; it starts nothing, and agents read it as yours.');
		expect(screen.getByText(NOTE_HINT, { exact: false })).toBeTruthy();
		await fireEvent.input(box(), { target: { value: 'tried X, it failed' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		expect(onsend.mock.calls).toEqual([['NOTE', 'tried X, it failed']]);
	});

	it('lists the modes in order: ask, do, note, and no plan', () => {
		setup(['ASK', 'DO', 'NOTE']);
		expect(screen.getAllByRole('radio').map((r) => r.parentElement?.textContent?.trim())).toEqual(['chat', 'do', 'note']);
		expect(screen.queryByRole('radio', { name: 'plan' })).toBeNull();
	});

	it('does not list do where the task does not take one (closed), and starts on ask', () => {
		const { radio } = setup(['ASK', 'NOTE']);
		expect(screen.queryByRole('radio', { name: 'do' })).toBeNull();
		expect(screen.getAllByRole('radio').map((r) => r.parentElement?.textContent?.trim())).toEqual(['chat', 'note']);
		expect(radio('chat').checked).toBe(true);
	});

	it('starts on do, where the task takes no ask', () => {
		const { radio } = setup(['DO', 'NOTE']);
		expect(radio('do').checked).toBe(true);
	});

	it('turns note off where the task does not take one', () => {
		const { radio } = setup(['ASK', 'DO']);
		expect(radio('note').disabled).toBe(true);
		expect(radio('chat').checked).toBe(true);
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
		expect(radio('chat').disabled).toBe(true);
		expect(radio('do').checked).toBe(true);
		expect(screen.getByText('Project gordon has no chat lane, so chat is off.')).toBeTruthy();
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
		setup(['ASK', 'DO'], [item(), item({ key: 'k2', label: 'chat', text: 'why?', state: 'stored' })]);
		const rows = within(screen.getByRole('list', { name: 'Messages being sent' })).getAllByRole('listitem');
		expect(rows.map((r) => r.textContent?.replace(/\s+/g, ' ').trim())).toEqual([
			'do wrap the call sending…',
			'chat why? sent · waiting for Gordon to record it'
		]);
	});

	it('keeps a recorded message listed, without a state, until the transcript holds it', () => {
		setup(['ASK', 'DO'], [item({ state: 'stored', outcome: { state: 'recorded' } }), item({ key: 'k2', text: 'second' })]);
		const rows = within(screen.getByRole('list', { name: 'Messages being sent' })).getAllByRole('listitem');
		expect(rows.map((r) => r.textContent?.replace(/\s+/g, ' ').trim())).toEqual(['do wrap the call', 'do second sending…']);
		expect(within(rows[0]).queryByRole('status')).toBeNull();
		expect(within(rows[0]).queryByRole('alert')).toBeNull();
		expect(within(rows[0]).queryByRole('button')).toBeNull();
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

	it('lists a message its stored row says was refused or failed, to edit or dismiss', async () => {
		const { ondiscard, box } = setup(
			['ASK', 'DO'],
			[
				item({ state: 'stored', outcome: { state: 'refused', unchanged: false, reason: 'project-not-configured' } }),
				item({ key: 'k2', text: 'second', state: 'stored', outcome: { state: 'failed', reason: 'dead-lettered' } })
			]
		);
		const rows = within(screen.getByRole('list', { name: 'Messages being sent' })).getAllByRole('listitem');
		expect(rows.map((r) => within(r).getByRole('alert').textContent)).toEqual([
			'refused: project-not-configured',
			'failed: dead-lettered'
		]);
		await fireEvent.click(within(rows[1]).getByRole('button', { name: 'Dismiss' }));
		expect(ondiscard.mock.calls).toEqual([['k2']]);
		expect(box().value).toBe('');
		await fireEvent.click(within(rows[0]).getByRole('button', { name: 'Edit' }));
		expect(ondiscard.mock.calls).toEqual([['k2'], ['k1']]);
		expect(box().value).toBe('wrap the call');
	});

	it('lists a message Gordon gave no answer for as unknown, to dismiss but not edit', async () => {
		const { ondiscard, box } = setup(['ASK', 'DO'], [item({ state: 'stored', outcome: { state: 'unknown' } })]);
		const row = within(screen.getByRole('list', { name: 'Messages being sent' })).getByRole('listitem');
		expect(within(row).getByRole('status').textContent).toBe(UNKNOWN_OUTCOME_TEXT);
		expect(within(row).queryByRole('alert')).toBeNull();
		expect(within(row).queryByRole('button', { name: 'Edit' })).toBeNull();
		await fireEvent.click(within(row).getByRole('button', { name: 'Dismiss' }));
		expect(ondiscard.mock.calls).toEqual([['k1']]);
		expect(box().value).toBe('');
	});

	it("says what a do does on the task: the page's hint, else a run of the agent", async () => {
		setup(['ASK', 'DO'], [], DO_HINTS.archived);
		await fireEvent.click(screen.getByRole('radio', { name: 'do' }));
		expect(screen.getByText(/the task is archived \(read-only\), so Gordon refuses a do on it/)).toBeTruthy();
		expect(screen.getByRole('radio', { name: 'do' }).parentElement?.getAttribute('title')).toBe(DO_HINTS.archived);
	});

	it('says a do runs the agent when the page gives no hint', async () => {
		setup(['ASK', 'DO']);
		await fireEvent.click(screen.getByRole('radio', { name: 'do' }));
		expect(screen.getByText(/the task's agent runs on this message/)).toBeTruthy();
	});

	it('keeps what is being written when a failed message is given up', async () => {
		const { box } = setup(['ASK', 'DO'], [item({ state: 'failed', error: 'x' })]);
		await fireEvent.input(box(), { target: { value: 'something new' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Edit' }));
		expect(box().value).toBe('something new');
	});

	it('lists no mode without a choice and sends to the default one', async () => {
		const onsend = vi.fn();
		render(ReplyBox, { project: 'global', modes: ['ASK'], pending: [], onsend, onretry: vi.fn(), ondiscard: vi.fn(), choose: false });
		expect(screen.queryByRole('group', { name: 'Send as' })).toBeNull();
		expect(screen.queryAllByRole('radio')).toEqual([]);
		await fireEvent.input(screen.getByRole('textbox', { name: 'Message' }), { target: { value: 'what changed?' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		expect(onsend.mock.calls).toEqual([['ASK', 'what changed?']]);
	});

	it('lists the modes by default', () => {
		setup(['ASK']);
		expect(screen.getByRole('group', { name: 'Send as' })).toBeTruthy();
		expect(screen.getAllByRole('radio').map((r) => r.parentElement?.textContent?.trim())).toEqual(['chat', 'note']);
	});
});

describe('ReplyBox autofocus', () => {
	const handlers = { onsend: vi.fn(), onretry: vi.fn(), ondiscard: vi.fn() };
	const box = () => screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Message' });

	it('leaves the focus where it is by default', () => {
		render(ReplyBox, { project: 'gordon', modes: ['ASK'], pending: [], ...handlers });
		expect(document.activeElement).not.toBe(box());
	});

	it('focuses the message field once shown, so typing starts at once', () => {
		render(ReplyBox, { project: 'gordon', modes: ['ASK'], pending: [], ...handlers, autofocus: true });
		expect(document.activeElement).toBe(box());
	});

	it('focuses the field when it shows up later, and does not take the focus back after that', async () => {
		const { rerender } = render(ReplyBox, { project: 'gordon', modes: [], pending: [], ...handlers, autofocus: true });
		expect(screen.queryByRole('textbox', { name: 'Message' })).toBeNull();
		await rerender({ modes: ['ASK'] });
		expect(document.activeElement).toBe(box());
		box().blur();
		await rerender({ modes: [] });
		await rerender({ modes: ['ASK'] });
		expect(document.activeElement).toBe(document.body);
	});
});
