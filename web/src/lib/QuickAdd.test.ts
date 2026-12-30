import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ApiError } from './api';
import type { Outcome } from './commands';
import { PLAN_NOW, type Draft, type QuickAdd as Parse } from './newtask';
import { CREATE_POLL_MS, CREATED_NOTICE_MS } from './newtaskoutcome';
import { chip, fakeApi, keys, OPTIONS, parsed } from './newtask.fixture';
import { NOTICE_OUTRO_MS } from './motion';
import QuickAdd from './QuickAdd.svelte';

const DELAY = 100;

beforeEach(() => {
	vi.useFakeTimers();
});

afterEach(() => {
	vi.useRealTimers();
});

async function settle(ms = 0) {
	await act(() => vi.advanceTimersByTimeAsync(ms));
}

function agentError(name: string): string | null {
	return ['claude-opus', 'gpt-sol'].includes(name) ? null : `no agent "${name}"`;
}

/** As the Go parser's value: only chat (stored as ask), ask and do are modes, an ops mode needs
 * the form, and a second mode token is flagged, so one MODE chip at most has a value. */
function modeError(name: string, mode: string | null): string | null {
	if (!['do', 'ask', 'chat'].includes(name)) {
		return name === 'ops'
			? 'mode ops needs an ops target: pick ops and its target in the form'
			: `no mode or flag "${name}"`;
	}
	return mode === null ? null : `the mode is already ${mode === 'ask' ? 'chat' : mode}`;
}

/** Parses as the Go parser would the few lines these tests type: an
 * @agent, *mode or +project token becomes a chip, an unknown or repeated one a flagged chip,
 * and a backslash makes it text. */
function parser(line: string, project: string | null): Parse {
	const chips = [];
	let agent: string | null = 'gpt-sol';
	let cores: string | null = null;
	let memory: string | null = null;
	let mode: string | null = null;
	for (const m of line.matchAll(/(?<=^|\s)([@*])(\S+)/g)) {
		const isAgent = m[1] === '@';
		const kind = isAgent ? ('AGENT' as const) : ('MODE' as const);
		const error = isAgent ? agentError(m[2]) : modeError(m[2], mode);
		const value = !isAgent && m[2] === 'chat' ? 'ask' : m[2];
		chips.push(chip({ kind, start: m.index, end: m.index + m[0].length, text: m[0], value: error ? null : value, error }));
		if (error === null && isAgent) {
			agent = value;
		} else if (error === null) {
			mode = value;
		}
	}
	const named = /(?<=^|\s)\+(\S+)/.exec(line);
	if (named) {
		const known = OPTIONS.some((o) => o.project === named[1]);
		const error = known ? null : `no project "${named[1]}"`;
		const end = named.index + named[0].length;
		chips.push(chip({ kind: 'PROJECT', start: named.index, end, text: named[0], value: known ? named[1] : null, error }));
		if (known) {
			project = named[1];
		}
	}
	const selected = OPTIONS.find((o) => o.project === project);
	for (const m of line.matchAll(/(?<=^|\s)(cores:|mem:)(\S+)/g)) {
		const isCores = m[1] === 'cores:';
		const choices = isCores ? selected?.cores : selected?.memory;
		const choice = choices?.find((c) => c.name.toLowerCase() === m[2].toLowerCase());
		const kind = isCores ? ('CORES' as const) : ('MEMORY' as const);
		const resource = isCores ? 'cores' : 'memory';
		chips.push(chip({
			kind, start: m.index, end: m.index + m[0].length, text: m[0], value: choice?.name ?? null,
			error: choice ? null : `no ${resource} choice "${m[2]}"`
		}));
		if (choice) {
			if (isCores) cores = choice.name;
			else memory = choice.name;
		}
	}
	const title = line
		.replace(/(?<=^|\s)\+\S+/g, '')
		.replace(/(?<=^|\s)[@*]\S+/g, '')
		.replace(/(?<=^|\s)(?:cores:|mem:)\S+/g, '')
		.replace(/\\([@*])/g, '$1')
		.replace(/\s+/g, ' ')
		.trim();
	const problems = [...(project === null ? ['name a project: +project'] : []), ...(title === '' ? ['the title is empty'] : [])];
	return parsed(line, {
		title,
		project,
		agent,
		cores,
		memory,
		// The mode a valid *mode token names (ask for *chat), else the parse's default.
		...(mode !== null ? { mode: mode.toUpperCase().replace('-', '_') as Parse['mode'] } : {}),
		chips,
		problems,
		ok: problems.length === 0 && chips.every((c) => c.error === null)
	});
}

function mount(project: string | null = 'gordon', outcome?: (project: string, key: string) => Promise<Outcome>) {
	const { api, created } = fakeApi(parser);
	const forms: { draft: Draft; notCarried: string[] }[] = [];
	const made: string[] = [];
	const { unmount } = render(QuickAdd, {
		options: OPTIONS,
		project,
		parse: api.parse,
		create: api.create,
		newKey: keys(),
		onform: (draft: Draft, notCarried: string[]) => forms.push({ draft, notCarried }),
		oncreated: (p: string) => made.push(p),
		outcome,
		parseDelayMs: DELAY
	});
	return { api, created, forms, made, unmount, line: screen.getByRole<HTMLInputElement>('textbox', { name: 'Quick add' }) };
}

async function type(line: HTMLInputElement, text: string) {
	await fireEvent.input(line, { target: { value: text } });
}

function target() {
	return document.querySelector('.target')?.textContent?.replace(/\s+/g, ' ').trim();
}

function chips() {
	return within(screen.getByRole('list', { name: 'Recognized in the line' })).getAllByRole('listitem');
}

describe('QuickAdd', () => {
	it('takes the focus and parses the line once it rests', async () => {
		const { api, line } = mount();
		expect(document.activeElement).toBe(line);
		await type(line, 'Fix @gpt');
		await type(line, 'Fix @gpt-sol');
		expect(api.parse).not.toHaveBeenCalled();
		await settle(DELAY);
		expect(api.parse.mock.calls).toEqual([['Fix @gpt-sol', 'gordon']]);
		expect(chips().map((c) => c.textContent?.replace(/\s+/g, ' ').trim())).toEqual(['@gpt-sol ×']);
		expect(screen.getByText('Fix').className).toContain('title');
		expect(screen.getByText('gpt-sol · chat · high')).toBeTruthy();
		expect(line.getAttribute('aria-invalid')).toBeNull();
	});

	it('shows the project the task goes to before a word is typed, and the one +project names once read', async () => {
		const { line } = mount();
		expect(target()).toBe('Creates in gordon');
		expect(line.getAttribute('aria-describedby')?.split(' ').map((id) => document.getElementById(id)?.className.split(' ')[0])).toEqual([
			'target',
			'hint'
		]);
		await type(line, 'Fix it +wiki');
		await settle(DELAY);
		expect(target()).toBe('Creates in wiki');
		expect(screen.getByText('wiki', { selector: 'strong' }).className).toContain('project');
	});

	it('flags a task with no project yet, in the banner', async () => {
		const { line } = mount(null);
		expect(target()).toBe('No project yet: add +project to the line.');
		expect(screen.getByText(/^No project yet/).className).toContain('missing');
		await type(line, 'Fix it +gordon');
		await settle(DELAY);
		expect(target()).toBe('Creates in gordon');
		expect(screen.getByText(/^Creates in/).className).not.toContain('missing');
	});

	it('keeps flagging a task with no project once a line without +project is read', async () => {
		const { line } = mount(null);
		await type(line, 'Fix it');
		await settle(DELAY);
		expect(target()).toBe('No project yet: add +project to the line.');
		expect(screen.getByText(/^No project yet/).className).toContain('missing');
	});

	it.each([null, 'gordon'])('names the +project that names no project in the banner, with panel project %s', async (project) => {
		const { line } = mount(project);
		await type(line, 'Fix +nope');
		await settle(DELAY);
		expect(target()).toBe('+nope: no project "nope".');
		expect(document.querySelector('.target')?.className).toContain('missing');
	});

	it('flags a token that names nothing, on its chip', async () => {
		const { line } = mount();
		await type(line, 'Fix *dooo @nobody');
		await settle(DELAY);
		const [mode, agent] = chips();
		expect(mode.className).toContain('danger');
		expect(mode.textContent).toContain('no mode or flag "dooo"');
		expect(agent.textContent).toContain('no agent "nobody"');
		expect(line.getAttribute('aria-invalid')).toBe('true');
	});

	it('shows resource chips and refuses an unknown resource without saving', async () => {
		const { created, line } = mount();
		await type(line, 'Build cores:cores:8 mem:memory:16');
		await settle(DELAY);
		expect(chips().map((c) => c.textContent?.replace(/\s+/g, ' ').trim())).toEqual([
			'cores:cores:8 ×', 'mem:memory:16 ×'
		]);
		await fireEvent.keyDown(line, { key: 'Enter' });
		await settle();
		expect(created[0].draft).toMatchObject({ title: 'Build', cores: 'cores:8', memory: 'memory:16' });

		await type(line, 'Build cores:unknown');
		await fireEvent.keyDown(line, { key: 'Enter' });
		await settle(DELAY);
		expect(created).toHaveLength(1);
		expect(chips()[0].className).toContain('danger');
		expect(screen.getByRole('alert').textContent).toContain('cores:unknown: no cores choice "unknown"');
	});

	it('removes a chip by putting its text back in the title', async () => {
		const { line } = mount();
		await type(line, 'Fix @gpt-sol now');
		await settle(DELAY);
		await fireEvent.click(screen.getByRole('button', { name: 'Remove @gpt-sol: keep it as text' }));
		await settle();
		expect(line.value).toBe('Fix \\@gpt-sol now');
		expect(screen.queryByRole('list', { name: 'Recognized in the line' })).toBeNull();
		expect(screen.getByText('Fix @gpt-sol now').className).toContain('title');
		expect(document.activeElement).toBe(line);
	});

	it('saves the line for later on Enter, with what its tokens set', async () => {
		const { created, made, line } = mount();
		await type(line, 'Fix it @claude-opus *do');
		await fireEvent.keyDown(line, { key: 'Enter' });
		await settle();
		expect(created).toHaveLength(1);
		expect(created[0]).toMatchObject({ key: 'k1', send: false });
		expect(created[0].draft).toMatchObject({ project: 'gordon', title: 'Fix it', agent: 'claude-opus', effort: '' });
		expect(made).toEqual(['gordon']);
		expect(line.value).toBe('');
		expect(screen.getByRole('status').textContent).toContain('“Fix it” is on its way to gordon: it waits in the backlog');
	});

	it.each([{ ctrlKey: true }, { metaKey: true }, { ctrlKey: true, shiftKey: true }])('plans now on Enter with %o', async (modifier) => {
		const { created, line } = mount();
		await type(line, "let's translate gordon to italian");
		await fireEvent.keyDown(line, { key: 'Enter', ...modifier });
		await settle();
		expect(created.map((c) => [c.draft.title, c.send])).toEqual([["let's translate gordon to italian", PLAN_NOW]]);
		expect(screen.getByRole('status').textContent).toContain('its project Session drafts a plan for you to review');
	});

	it.each([{ ctrlKey: true }, { metaKey: true }])('plans now on Enter with %o while the last word is composed', async (modifier) => {
		const { created, line } = mount();
		await type(line, 'Why is it slow');
		await fireEvent.keyDown(line, { key: 'Enter', isComposing: true, ...modifier });
		await settle();
		expect(created.map((c) => [c.draft.title, c.send])).toEqual([['Why is it slow', PLAN_NOW]]);
	});

	it('starts now on Shift+Enter', async () => {
		const { created, line } = mount();
		await type(line, 'Why is it slow *chat');
		await fireEvent.keyDown(line, { key: 'Enter', shiftKey: true });
		await settle();
		expect(created.map((c) => [c.draft.title, c.draft.mode, c.send])).toEqual([['Why is it slow', 'ASK', true]]);
		expect(screen.getByRole('status').textContent).toContain('its first message follows');
	});

	it.each(['ask', 'chat'])('refuses to plan now a line whose *%s token names another mode than do', async (token) => {
		const { created, line } = mount();
		await type(line, `Clean the bucket *${token}`);
		await fireEvent.keyDown(line, { key: 'Enter', ctrlKey: true });
		await settle();
		expect(created).toEqual([]);
		expect(screen.getByRole('alert').textContent).toBe(
			"Not saved. Plan makes a do task: remove the line's chat mode token, or press Enter."
		);
		expect(line.value).toBe(`Clean the bucket *${token}`);
	});

	it('refuses to plan now a line whose *ops token the parser flags', async () => {
		const { created, line } = mount();
		await type(line, 'Clean the bucket *ops');
		await fireEvent.keyDown(line, { key: 'Enter', ctrlKey: true });
		await settle();
		expect(created).toEqual([]);
		expect(screen.getByRole('alert').textContent).toBe(
			'Not saved. *ops: mode ops needs an ops target: pick ops and its target in the form'
		);
	});

	it('plans now a line whose *mode token is do', async () => {
		const { created, line } = mount();
		await type(line, 'Clean the bucket *do');
		await fireEvent.keyDown(line, { key: 'Enter', ctrlKey: true });
		await settle();
		expect(created.map((c) => [c.draft.title, c.send])).toEqual([['Clean the bucket', PLAN_NOW]]);
	});

	it('says why a line with no idea is not planned', async () => {
		const { created, line } = mount();
		await type(line, '+gordon');
		await fireEvent.keyDown(line, { key: 'Enter', ctrlKey: true });
		await settle();
		expect(created).toEqual([]);
		expect(screen.getByRole('alert').textContent).toBe('Not saved. the title is empty');
	});

	it('plans nothing in a project without an ask lane', async () => {
		const { created, line } = mount('wiki');
		await type(line, 'Write the page');
		await fireEvent.keyDown(line, { key: 'Enter', ctrlKey: true });
		await settle();
		expect(created).toEqual([]);
		expect(screen.getByRole('alert').textContent).toBe('Not saved. wiki has no chat lane: Plan needs one.');
	});

	it('leaves Shift+Enter to the input method while a word is composed', async () => {
		const { created, line } = mount();
		await type(line, 'Why is it slow');
		const enter = await fireEvent.keyDown(line, { key: 'Enter', shiftKey: true, isComposing: true });
		await settle();
		expect(enter).toBe(true);
		expect(created).toEqual([]);
		expect(line.value).toBe('Why is it slow');
	});

	it('leaves a bare Enter or Tab to the input method while a word is composed', async () => {
		const { created, forms, line } = mount();
		await type(line, 'Why is it slow');
		const enter = await fireEvent.keyDown(line, { key: 'Enter', isComposing: true });
		const tab = await fireEvent.keyDown(line, { key: 'Tab', isComposing: true });
		await settle();
		expect([enter, tab]).toEqual([true, true]);
		expect(created).toEqual([]);
		expect(forms).toEqual([]);
		expect(line.value).toBe('Why is it slow');
	});

	it('saves nothing while a token is flagged or the line has a problem', async () => {
		const { created, line } = mount(null);
		await type(line, 'Fix @nobody');
		await fireEvent.keyDown(line, { key: 'Enter' });
		await settle();
		expect(created).toEqual([]);
		expect(screen.getByRole('alert').textContent).toBe('Not saved. name a project: +project; @nobody: no agent "nobody"');
		expect(line.value).toBe('Fix @nobody');
	});

	it('keeps the line and its key when the save fails, and uses a new key for the next task', async () => {
		const { api, created, line } = mount();
		api.create.mockRejectedValueOnce(new Error('database unavailable'));
		await type(line, 'Fix it');
		await fireEvent.keyDown(line, { key: 'Enter' });
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('Could not save the task: database unavailable');
		expect(line.value).toBe('Fix it');
		await fireEvent.keyDown(line, { key: 'Enter' });
		await settle();
		expect(api.create.mock.calls.map((c) => c[1])).toEqual(['k1', 'k1']);
		await type(line, 'Another');
		await fireEvent.keyDown(line, { key: 'Enter' });
		await settle();
		expect(created.map((c) => c.key)).toEqual(['k1', 'k2']);
	});

	it('says so when the task was already stored by an earlier attempt', async () => {
		const { api, line } = mount();
		api.create.mockResolvedValueOnce({ project: 'gordon', command: 'create-task', duplicate: true });
		await type(line, 'Fix it');
		await fireEvent.keyDown(line, { key: 'Enter' });
		await settle();
		expect(screen.getByRole('status').textContent).toContain('Gordon already had “Fix it”');
	});

	it('opens the full form on Tab with the line\'s draft, and says what it could not carry', async () => {
		const { forms, created, line } = mount();
		await type(line, 'Fix it @claude-opus *dooo');
		const tab = new KeyboardEvent('keydown', { key: 'Tab', bubbles: true, cancelable: true });
		line.dispatchEvent(tab);
		await settle();
		expect(tab.defaultPrevented).toBe(true);
		expect(forms).toHaveLength(1);
		expect(forms[0].draft).toMatchObject({ project: 'gordon', title: 'Fix it', agent: 'claude-opus' });
		expect(forms[0].notCarried).toEqual(['*dooo: no mode or flag "dooo"']);
		expect(created).toEqual([]);
	});

	it('says on Tab that the form makes no chat task of a *chat line', async () => {
		const { forms, line } = mount();
		await type(line, 'Why it fails *chat');
		line.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab', bubbles: true, cancelable: true }));
		await settle();
		expect(forms[0].notCarried).toEqual([
			'*chat: the form makes code and ops tasks; press Enter on the line to save a chat task.'
		]);
	});

	it('carries a *do line to the form with nothing to say of its mode', async () => {
		const { forms, line } = mount();
		await type(line, 'Fix it *do');
		line.dispatchEvent(new KeyboardEvent('keydown', { key: 'Tab', bubbles: true, cancelable: true }));
		await settle();
		expect(forms[0].draft.mode).toBe('DO');
		expect(forms[0].notCarried).toEqual([]);
	});

	it('leaves Shift+Tab to the browser, so the chips stay reachable', async () => {
		const { forms, line } = mount();
		const back = new KeyboardEvent('keydown', { key: 'Tab', shiftKey: true, bubbles: true, cancelable: true });
		line.dispatchEvent(back);
		await settle();
		expect(back.defaultPrevented).toBe(false);
		expect(forms).toEqual([]);
	});

	it('opens an empty form on Tab from an empty line, without a parse', async () => {
		const { api, forms, line } = mount('wiki');
		await fireEvent.keyDown(line, { key: 'Tab' });
		await settle();
		expect(forms[0].draft).toMatchObject({ project: 'wiki', title: '', mode: 'DO' });
		expect(api.parse).not.toHaveBeenCalled();
	});

	it('says so on Tab when the line cannot be read, instead of dropping it', async () => {
		const { api, forms, line } = mount();
		api.parse.mockRejectedValue(new Error('database unavailable'));
		await type(line, 'Fix @gpt-sol');
		await fireEvent.keyDown(line, { key: 'Tab' });
		await settle();
		expect(forms[0].draft.title).toBe('Fix @gpt-sol');
		expect(forms[0].notCarried).toEqual(['The line could not be read: its tokens are in the title as text.']);
	});

	it('drops the answer to an older line', async () => {
		const { api, line } = mount();
		let release: (p: Parse) => void = () => {};
		api.parse.mockImplementationOnce(() => new Promise<Parse>((r) => (release = r)));
		await type(line, 'Old @gpt-sol');
		await settle(DELAY);
		await type(line, 'New');
		release(parser('Old @gpt-sol', 'gordon'));
		await settle();
		expect(screen.queryByRole('list', { name: 'Recognized in the line' })).toBeNull();
		await settle(DELAY);
		expect(screen.getByText('New').className).toContain('title');
	});

	it('refuses a line over the API\'s bound without sending it', async () => {
		const { api, created, line } = mount();
		await type(line, 'x'.repeat(2049));
		await settle(DELAY);
		expect(screen.getByText(/The line is over 2048 bytes/)).toBeTruthy();
		await fireEvent.keyDown(line, { key: 'Enter' });
		await settle();
		expect(api.parse).not.toHaveBeenCalled();
		expect(created).toEqual([]);
		expect(screen.getByRole('alert').textContent).toBe('The line is too long.');
	});
});

describe('QuickAdd key and outcome', () => {
	it('asks before saving in another project after a failure that may have stored the task', async () => {
		const { api, line } = mount();
		api.create.mockRejectedValueOnce(new ApiError('database unavailable'));
		await type(line, 'Fix it');
		await fireEvent.keyDown(line, { key: 'Enter' });
		await settle();
		await type(line, 'Fix it +wiki');
		await fireEvent.keyDown(line, { key: 'Enter' });
		await settle(DELAY);
		expect(api.create).toHaveBeenCalledTimes(1);
		expect(screen.getByRole('alert').textContent).toContain('The earlier attempt may have been stored in gordon: saving in wiki');
		await fireEvent.click(screen.getByRole('button', { name: 'Save in wiki anyway' }));
		await settle();
		expect(api.create.mock.calls.map((c) => [c[0].project, c[1]])).toEqual([
			['gordon', 'k1'],
			['wiki', 'k2']
		]);
	});

	it('takes a new key for another project at once after a refusal the API answered', async () => {
		const { api, line } = mount();
		api.create.mockRejectedValueOnce(new ApiError('bad command: x', true));
		await type(line, 'Fix it');
		await fireEvent.keyDown(line, { key: 'Enter' });
		await settle();
		await type(line, 'Fix it +wiki');
		await fireEvent.keyDown(line, { key: 'Enter' });
		await settle(DELAY);
		expect(api.create.mock.calls.map((c) => [c[0].project, c[1]])).toEqual([
			['gordon', 'k1'],
			['wiki', 'k2']
		]);
	});

	it('takes a new key for another send kind at once after a refusal the API answered', async () => {
		const { api, line } = mount();
		api.create.mockRejectedValueOnce(new ApiError('bad command: x', true));
		await type(line, 'Fix it');
		await fireEvent.keyDown(line, { key: 'Enter' });
		await settle();
		await type(line, 'Fix it');
		await fireEvent.keyDown(line, { key: 'Enter', ctrlKey: true });
		await settle(DELAY);
		expect(api.create.mock.calls.map((c) => [c[0].project, c[1], c[2]])).toEqual([
			['gordon', 'k1', false],
			['gordon', 'k2', PLAN_NOW]
		]);
	});

	it('says a stored task was created, then collapses the notice after CREATED_NOTICE_MS', async () => {
		const outcome = vi.fn(async (): Promise<Outcome> => ({ state: 'recorded' }));
		const { line } = mount('gordon', outcome);
		await type(line, 'Fix it');
		await fireEvent.keyDown(line, { key: 'Enter' });
		await settle(CREATE_POLL_MS);
		expect(screen.getByRole('status').textContent).toBe('“Fix it” was created in gordon: it waits in the backlog.');
		await settle(CREATED_NOTICE_MS - 1);
		expect(screen.getByRole('status').textContent).toBe('“Fix it” was created in gordon: it waits in the backlog.');
		await settle(1);
		expect(screen.getByRole('status').textContent).toBe('“Fix it” was created in gordon: it waits in the backlog.');
		await settle();
		await settle(NOTICE_OUTRO_MS - 1);
		expect(screen.getByRole('status').textContent).toBe('“Fix it” was created in gordon: it waits in the backlog.');
		await act(() => vi.runOnlyPendingTimersAsync());
		expect(screen.queryByRole('status')).toBeNull();
	});

	it('stops the pending fade when it is unmounted before the notice of a created task clears', async () => {
		const outcome = vi.fn(async (): Promise<Outcome> => ({ state: 'recorded' }));
		const { line, unmount } = mount('gordon', outcome);
		await type(line, 'Fix it');
		await fireEvent.keyDown(line, { key: 'Enter' });
		await settle(CREATE_POLL_MS);
		expect(screen.getByRole('status').textContent).toBe('“Fix it” was created in gordon: it waits in the backlog.');
		const pending = vi.getTimerCount();
		unmount();
		expect(vi.getTimerCount()).toBe(pending - 1);
	});

	it('keeps the notice of the next task when the one before it fades', async () => {
		const outcome = vi
			.fn<(project: string, key: string) => Promise<Outcome>>()
			.mockImplementation(async (_project, key) => (key === 'k1' ? { state: 'recorded' } : { state: 'waiting' }));
		const { line } = mount('gordon', outcome);
		await type(line, 'Fix it');
		await fireEvent.keyDown(line, { key: 'Enter' });
		await settle(CREATE_POLL_MS);
		await type(line, 'Fix that');
		await fireEvent.keyDown(line, { key: 'Enter' });
		await settle(CREATED_NOTICE_MS);
		expect(screen.getByRole('status').textContent).toContain('“Fix that” is on its way to gordon');
	});

	it('says a stored task failed, and gives its line back', async () => {
		const outcome = vi.fn(async (): Promise<Outcome> => ({ state: 'failed', reason: 'no agent user' }));
		const { line } = mount('gordon', outcome);
		await type(line, 'Fix it');
		await fireEvent.keyDown(line, { key: 'Enter' });
		await settle();
		expect(line.value).toBe('');
		await settle(CREATE_POLL_MS);
		expect(outcome).toHaveBeenCalledWith('gordon', 'k1');
		await settle(CREATED_NOTICE_MS);
		const alert = screen.getByRole('alert');
		expect(alert.textContent).toContain('“Fix it” was not created in gordon: failed: no agent user.');
		await fireEvent.click(within(alert).getByRole('button', { name: 'Edit the line again' }));
		expect(line.value).toBe('Fix it');
	});

	it('keeps what was typed while the task was sent, and gives back the line that was sent', async () => {
		const outcome = vi.fn(async (): Promise<Outcome> => ({ state: 'failed', reason: 'no agent user' }));
		const { api, line } = mount('gordon', outcome);
		let release: () => void = () => {};
		api.create.mockImplementationOnce(
			(draft) =>
				new Promise((resolve) => {
					release = () => resolve({ project: draft.project, command: 'create-task', duplicate: false });
				})
		);
		await type(line, 'Fix it');
		await fireEvent.keyDown(line, { key: 'Enter' });
		await settle();
		await type(line, 'Fix it later');
		release();
		await settle();
		expect(line.value).toBe('Fix it later');
		expect(screen.getByRole('status').textContent).toContain('“Fix it” is on its way to gordon');
		await settle(CREATE_POLL_MS);
		await fireEvent.click(within(screen.getByRole('alert')).getByRole('button', { name: 'Edit the line again' }));
		expect(line.value).toBe('Fix it');
	});
});
