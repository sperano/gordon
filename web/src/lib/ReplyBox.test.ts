import { fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { DO_HINTS, NOTE_HINT, UNKNOWN_OUTCOME_TEXT, type MessageMode } from './commands';
import { CHAT_HINT, type ComposerVerb } from './composer';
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

interface Setup {
	modes?: MessageMode[];
	pending?: Tracked[];
	doHint?: string;
	verb?: ComposerVerb;
	reviseHint?: string;
}

function setup({ modes = ['ASK', 'NOTE'], pending = [], doHint, verb, reviseHint }: Setup = {}) {
	const onsend = vi.fn();
	const onretry = vi.fn();
	const ondiscard = vi.fn();
	render(ReplyBox, { project: 'gordon', modes, pending, onsend, onretry, ondiscard, doHint, verb, reviseHint });
	const box = () => screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Message' });
	const button = (name: string) => screen.getByRole<HTMLButtonElement>('button', { name });
	const buttons = () => within(screen.getByRole('group', { name: 'Send' })).getAllByRole<HTMLButtonElement>('button');
	const hint = () => document.querySelector('.hint')?.textContent?.trim();
	return { onsend, onretry, ondiscard, box, button, buttons, hint };
}

const REVISE_HINT = 'Revise: the gordon Session drafts v3 from your text.';

describe('ReplyBox', () => {
	it('lists Note and Chat, and no primary verb without one: Chat is the hint, the filled button and Ctrl+Enter', () => {
		const { buttons, hint } = setup();
		expect(buttons().map((b) => b.textContent?.trim())).toEqual(['Note', 'Chat']);
		expect(buttons().map((b) => b.className.includes('primary'))).toEqual([false, true]);
		expect(screen.queryByRole('radio')).toBeNull();
		expect(screen.queryByRole('group', { name: 'Send as' })).toBeNull();
		expect(hint()).toBe(CHAT_HINT);
		expect(screen.getByText(/sends as Chat\./)).toBeTruthy();
		expect(screen.getByRole('button', { name: 'Chat' }).getAttribute('aria-keyshortcuts')).toBe('Control+Enter Meta+Enter');
		expect(screen.getByRole('button', { name: 'Note' }).getAttribute('aria-keyshortcuts')).toBeNull();
		expect(screen.queryByText(/Shift/)).toBeNull();
		expect(screen.getByRole('textbox', { name: 'Message' }).getAttribute('placeholder')).toBe('Write a note, or chat about the task…');
	});

	it('sends the text with the button pressed, then clears the box', async () => {
		const { onsend, box, button } = setup();
		await fireEvent.input(box(), { target: { value: 'why this?' } });
		await fireEvent.click(button('Chat'));
		expect(box().value).toBe('');
		await fireEvent.input(box(), { target: { value: 'tried X, it failed' } });
		await fireEvent.click(button('Note'));
		expect(onsend.mock.calls).toEqual([
			['ASK', 'why this?'],
			['NOTE', 'tried X, it failed']
		]);
	});

	it('adds Send to agent as the primary verb on a started task, outlined with Ctrl+Shift+Enter, and sends it as a do', async () => {
		const { onsend, box, button, buttons, hint } = setup({ modes: ['ASK', 'DO', 'NOTE'], verb: 'DO' });
		expect(buttons().map((b) => b.textContent?.trim())).toEqual(['Note', 'Chat', 'Send to agent']);
		expect(buttons().map((b) => b.className.includes('primary'))).toEqual([false, true, false]);
		expect(button('Chat').getAttribute('aria-keyshortcuts')).toBe('Control+Enter Meta+Enter');
		expect(button('Send to agent').getAttribute('aria-keyshortcuts')).toBe('Control+Shift+Enter Meta+Shift+Enter');
		expect(document.querySelector('p.muted')?.textContent?.replace(/\s+/g, ' ').trim()).toBe(
			'Ctrl+Enter sends as Chat. Ctrl+Shift+Enter sends as Send to agent.'
		);
		expect(hint()).toBe(DO_HINTS.work);
		expect(box().getAttribute('placeholder')).toBe('Message the agent, or chat about the run…');
		await fireEvent.input(box(), { target: { value: 'wrap the call' } });
		await fireEvent.click(button('Send to agent'));
		expect(onsend.mock.calls).toEqual([['DO', 'wrap the call']]);
	});

	it('shows no Send to agent where the task takes no do, whatever the page says, and Ctrl+Enter sends Chat', async () => {
		const { onsend, box, buttons } = setup({ modes: ['ASK', 'NOTE'], verb: 'DO' });
		expect(buttons().map((b) => b.textContent?.trim())).toEqual(['Note', 'Chat']);
		await fireEvent.input(box(), { target: { value: 'why?' } });
		await fireEvent.keyDown(box(), { key: 'Enter', ctrlKey: true });
		expect(onsend.mock.calls).toEqual([['ASK', 'why?']]);
	});

	it('describes the primary verb again once the focused Revise is no longer offered', async () => {
		const props = { project: 'gordon', modes: ['ASK', 'NOTE'] as MessageMode[], pending: [], onsend: vi.fn(), onretry: vi.fn(), ondiscard: vi.fn() };
		const { rerender } = render(ReplyBox, { ...props, verb: 'REVISE', reviseHint: REVISE_HINT });
		await fireEvent.focus(screen.getByRole('button', { name: 'Revise' }));
		expect(document.querySelector('.hint')?.textContent?.trim()).toBe(REVISE_HINT);
		await rerender({ ...props, verb: undefined, reviseHint: REVISE_HINT });
		expect(screen.queryByRole('button', { name: 'Revise' })).toBeNull();
		expect(document.querySelector('.hint')?.textContent?.trim()).toBe(CHAT_HINT);
	});

	it('adds Revise as the primary verb on a plan proposed, with its hint, and sends it as REVISE', async () => {
		const { onsend, box, button, buttons, hint } = setup({ verb: 'REVISE', reviseHint: REVISE_HINT });
		expect(buttons().map((b) => b.textContent?.trim())).toEqual(['Note', 'Chat', 'Revise']);
		expect(hint()).toBe(REVISE_HINT);
		expect(document.querySelector('p.muted')?.textContent?.replace(/\s+/g, ' ').trim()).toBe(
			'Ctrl+Enter sends as Chat. Ctrl+Shift+Enter sends as Revise.'
		);
		expect(buttons().map((b) => b.className.includes('primary'))).toEqual([false, true, false]);
		expect(box().getAttribute('placeholder')).toBe('Say what to change in the plan…');
		await fireEvent.input(box(), { target: { value: 'split it in two' } });
		await fireEvent.click(button('Revise'));
		expect(onsend.mock.calls).toEqual([['REVISE', 'split it in two']]);
	});

	it('says what the focused or hovered button does, and the primary one again once it leaves', async () => {
		const { button, hint } = setup({ modes: ['ASK', 'DO', 'NOTE'], verb: 'DO' });
		await fireEvent.focus(button('Note'));
		expect(NOTE_HINT).toBe('Note: recorded in the thread; it starts nothing, and agents read it as yours.');
		expect(hint()).toBe(NOTE_HINT);
		await fireEvent.blur(button('Note'));
		expect(hint()).toBe(DO_HINTS.work);
		await fireEvent.mouseEnter(button('Chat'));
		expect(CHAT_HINT).toBe('Chat: the chat lane answers in seconds and changes nothing.');
		expect(hint()).toBe(CHAT_HINT);
		await fireEvent.mouseLeave(button('Chat'));
		expect(hint()).toBe(DO_HINTS.work);
	});

	it('sends Chat on Ctrl+Enter and Cmd+Enter, Send to agent on Ctrl+Shift+Enter and Cmd+Shift+Enter; Enter and Shift+Enter are new lines', async () => {
		const { onsend, box } = setup({ modes: ['ASK', 'DO', 'NOTE'], verb: 'DO' });
		await fireEvent.input(box(), { target: { value: 'one' } });
		expect(await fireEvent.keyDown(box(), { key: 'Enter' })).toBe(true);
		expect(await fireEvent.keyDown(box(), { key: 'Enter', shiftKey: true })).toBe(true);
		expect(onsend).not.toHaveBeenCalled();
		await fireEvent.keyDown(box(), { key: 'Enter', ctrlKey: true });
		await fireEvent.input(box(), { target: { value: 'two' } });
		await fireEvent.keyDown(box(), { key: 'Enter', metaKey: true });
		await fireEvent.input(box(), { target: { value: 'three' } });
		await fireEvent.keyDown(box(), { key: 'Enter', ctrlKey: true, shiftKey: true });
		await fireEvent.input(box(), { target: { value: 'four' } });
		await fireEvent.keyDown(box(), { key: 'Enter', metaKey: true, shiftKey: true });
		expect(onsend.mock.calls).toEqual([
			['ASK', 'one'],
			['ASK', 'two'],
			['DO', 'three'],
			['DO', 'four']
		]);
	});

	it('sends Chat on Ctrl+Enter and Revise on Ctrl+Shift+Enter on a plan proposed', async () => {
		const { onsend, box } = setup({ verb: 'REVISE', reviseHint: REVISE_HINT });
		await fireEvent.input(box(), { target: { value: 'why?' } });
		await fireEvent.keyDown(box(), { key: 'Enter', ctrlKey: true });
		await fireEvent.input(box(), { target: { value: 'fewer steps' } });
		await fireEvent.keyDown(box(), { key: 'Enter', ctrlKey: true, shiftKey: true });
		expect(onsend.mock.calls).toEqual([
			['ASK', 'why?'],
			['REVISE', 'fewer steps']
		]);
	});

	it('sends nothing on Ctrl+Shift+Enter without a primary verb, and the text stays', async () => {
		const { onsend, box } = setup();
		await fireEvent.input(box(), { target: { value: 'why?' } });
		await fireEvent.keyDown(box(), { key: 'Enter', ctrlKey: true, shiftKey: true });
		expect(onsend).not.toHaveBeenCalled();
		expect(box().value).toBe('why?');
	});

	it('sends Chat on Ctrl+Enter without a primary verb', async () => {
		const { onsend, box } = setup();
		await fireEvent.input(box(), { target: { value: 'why?' } });
		await fireEvent.keyDown(box(), { key: 'Enter', ctrlKey: true });
		expect(onsend.mock.calls).toEqual([['ASK', 'why?']]);
	});

	it('turns note off where the task does not take one', () => {
		const { button } = setup({ modes: ['ASK', 'DO'], verb: 'DO' });
		expect(button('Note').disabled).toBe(true);
		expect(button('Chat').disabled).toBe(false);
	});

	it('does not send a blank message, and says so', async () => {
		const { onsend, box, button } = setup();
		await fireEvent.input(box(), { target: { value: '  ' } });
		await fireEvent.click(button('Chat'));
		expect(onsend).not.toHaveBeenCalled();
		expect(screen.getByRole('alert').textContent).toBe('Write a message first.');
		await fireEvent.input(box(), { target: { value: 'x' } });
		expect(screen.queryByRole('alert')).toBeNull();
	});

	it('turns chat off, with the reason, where the project has no chat lane: Send to agent stays, filled, on both chords', async () => {
		const { onsend, box, button, buttons, hint } = setup({ modes: ['DO', 'NOTE'], verb: 'DO' });
		expect(button('Chat').disabled).toBe(true);
		expect(buttons().map((b) => b.className.includes('primary'))).toEqual([false, false, true]);
		expect(button('Chat').getAttribute('aria-keyshortcuts')).toBeNull();
		expect(button('Send to agent').getAttribute('aria-keyshortcuts')).toBe(
			'Control+Enter Meta+Enter Control+Shift+Enter Meta+Shift+Enter'
		);
		expect(screen.queryByText(/Shift/)).toBeNull();
		expect(hint()).toBe(DO_HINTS.work);
		expect(screen.getByText('Project gordon has no chat lane, so chat is off.')).toBeTruthy();
		await fireEvent.input(box(), { target: { value: 'go' } });
		await fireEvent.keyDown(box(), { key: 'Enter', ctrlKey: true });
		await fireEvent.input(box(), { target: { value: 'again' } });
		await fireEvent.keyDown(box(), { key: 'Enter', ctrlKey: true, shiftKey: true });
		expect(onsend.mock.calls).toEqual([
			['DO', 'go'],
			['DO', 'again']
		]);
	});

	it('sends nothing on Ctrl+Enter, and says no shortcut, with chat off and no verb; the note hint stands', async () => {
		const { onsend, box, hint } = setup({ modes: ['NOTE'] });
		expect(hint()).toBe(NOTE_HINT);
		expect(screen.queryByText(/sends as/)).toBeNull();
		await fireEvent.input(box(), { target: { value: 'go' } });
		await fireEvent.keyDown(box(), { key: 'Enter', ctrlKey: true });
		expect(onsend).not.toHaveBeenCalled();
	});

	it('shows no box, and why, for a task of a project Gordon does not route', () => {
		setup({ modes: [] });
		expect(screen.queryByRole('textbox')).toBeNull();
		expect(screen.getByRole('note').textContent).toContain("project gordon is not in Gordon's routing configuration");
	});

	it('lists a message being sent, then waiting to be recorded', () => {
		setup({ modes: ['ASK', 'DO'], pending: [item(), item({ key: 'k2', label: 'chat', text: 'why?', state: 'stored' })] });
		const rows = within(screen.getByRole('list', { name: 'Messages being sent' })).getAllByRole('listitem');
		expect(rows.map((r) => r.textContent?.replace(/\s+/g, ' ').trim())).toEqual([
			'do wrap the call sending…',
			'chat why? sent · waiting for Gordon to record it'
		]);
	});

	it('keeps a recorded message listed, without a state, until the transcript holds it', () => {
		setup({ modes: ['ASK', 'DO'], pending: [item({ state: 'stored', outcome: { state: 'recorded' } }), item({ key: 'k2', text: 'second' })] });
		const rows = within(screen.getByRole('list', { name: 'Messages being sent' })).getAllByRole('listitem');
		expect(rows.map((r) => r.textContent?.replace(/\s+/g, ' ').trim())).toEqual(['do wrap the call', 'do second sending…']);
		expect(within(rows[0]).queryByRole('status')).toBeNull();
		expect(within(rows[0]).queryByRole('alert')).toBeNull();
		expect(within(rows[0]).queryByRole('button')).toBeNull();
	});

	it('offers a failed message again under its key, or back in the box for editing', async () => {
		const { onretry, ondiscard, box } = setup({ modes: ['ASK', 'DO'], pending: [item({ state: 'failed', error: 'Gordon is unreachable' })] });
		expect(screen.getByRole('alert').textContent).toBe('not sent: Gordon is unreachable');
		await fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
		expect(onretry.mock.calls).toEqual([['k1']]);
		await fireEvent.click(screen.getByRole('button', { name: 'Edit' }));
		expect(ondiscard.mock.calls).toEqual([['k1']]);
		expect(box().value).toBe('wrap the call');
	});

	it('lists a message its stored row says was refused or failed, to edit or dismiss', async () => {
		const { ondiscard, box } = setup({
			modes: ['ASK', 'DO'],
			pending: [
				item({ state: 'stored', outcome: { state: 'refused', unchanged: false, reason: 'project-not-configured' } }),
				item({ key: 'k2', text: 'second', state: 'stored', outcome: { state: 'failed', reason: 'dead-lettered' } })
			]
		});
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
		const { ondiscard, box } = setup({ modes: ['ASK', 'DO'], pending: [item({ state: 'stored', outcome: { state: 'unknown' } })] });
		const row = within(screen.getByRole('list', { name: 'Messages being sent' })).getByRole('listitem');
		expect(within(row).getByRole('status').textContent).toBe(UNKNOWN_OUTCOME_TEXT);
		expect(within(row).queryByRole('alert')).toBeNull();
		expect(within(row).queryByRole('button', { name: 'Edit' })).toBeNull();
		await fireEvent.click(within(row).getByRole('button', { name: 'Dismiss' }));
		expect(ondiscard.mock.calls).toEqual([['k1']]);
		expect(box().value).toBe('');
	});

	it("says what Send to agent does on the task: the page's hint, else a run of the agent", async () => {
		const { hint } = setup({ modes: ['ASK', 'DO'], verb: 'DO', doHint: DO_HINTS.archived });
		expect(hint()).toBe(DO_HINTS.archived);
	});

	it('says Send to agent runs the agent when the page gives no hint', () => {
		const { hint } = setup({ modes: ['ASK', 'DO'], verb: 'DO' });
		expect(hint()).toBe("Send to agent: the task's agent runs on this message, after the run answering the task.");
	});

	it('keeps what is being written when a failed message is given up', async () => {
		const { box } = setup({ modes: ['ASK', 'DO'], pending: [item({ state: 'failed', error: 'x' })] });
		await fireEvent.input(box(), { target: { value: 'something new' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Edit' }));
		expect(box().value).toBe('something new');
	});

	it('lists no mode without a choice and sends to the default one, with one Send button, Ctrl+Enter or Ctrl+Shift+Enter', async () => {
		const onsend = vi.fn();
		render(ReplyBox, { project: 'global', modes: ['ASK'], pending: [], onsend, onretry: vi.fn(), ondiscard: vi.fn(), choose: false, verb: 'REVISE' });
		expect(screen.queryByRole('group', { name: 'Send' })).toBeNull();
		expect(screen.queryByRole('button', { name: 'Revise' })).toBeNull();
		const box = screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Message' });
		expect(box.getAttribute('placeholder')).toBe('Reply… (Ctrl+Enter sends)');
		await fireEvent.input(box, { target: { value: 'what changed?' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		await fireEvent.input(box, { target: { value: 'and now?' } });
		await fireEvent.keyDown(box, { key: 'Enter', ctrlKey: true });
		await fireEvent.input(box, { target: { value: 'and then?' } });
		await fireEvent.keyDown(box, { key: 'Enter', ctrlKey: true, shiftKey: true });
		expect(onsend.mock.calls).toEqual([
			['ASK', 'what changed?'],
			['ASK', 'and now?'],
			['ASK', 'and then?']
		]);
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
