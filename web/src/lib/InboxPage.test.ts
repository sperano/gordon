import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import InboxPage from './InboxPage.svelte';
import { inboxTitle, type Inbox as InboxData } from './inbox';
import { unreadChat } from './chatreads.fixture';
import { task } from './inbox.fixture';
import { account, limitWindow } from './limits.fixture';

const NOW = Date.parse('2026-12-06T12:00:00Z');
const REFRESH = 1000;

const FULL: InboxData = {
	waitingOnYou: [
		task({ id: '7', title: 'Answer me', project: 'hollingsworth', mode: 'OPS', agent: 'codex', local: true }),
		task({ id: '8', title: 'Second', updatedAt: '2026-12-04T12:00:00Z', origin: 'CLUSTER_TRIAGE' })
	],
	awaitingApproval: [task({ id: '5', title: 'Approve me', status: 'BACKLOG', agent: 'claude-opus' })],
	readyToMerge: [
		task({
			id: '6',
			title: 'Ready now',
			status: 'READY_TO_MERGE',
			pullRequests: [{ repository: 'sperano/gordon', number: 66, url: 'https://github.com/sperano/gordon/pull/66' }]
		})
	],
	review: [task({ id: '9', title: 'Merge me', status: 'REVIEW', effort: 'high', manualSteps: true })],
	unreadChats: [],
	accounts: []
};

/** A load answering each of answers in turn, then the last one again. */
function loader(...answers: (InboxData | Error)[]) {
	return vi.fn(async () => {
		const next = answers.length > 1 ? answers.shift()! : answers[0];
		if (next instanceof Error) {
			throw next;
		}
		return next;
	});
}

function setVisibility(state: DocumentVisibilityState) {
	Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => state });
	document.dispatchEvent(new Event('visibilitychange'));
}

beforeEach(() => {
	vi.useFakeTimers();
	Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => 'visible' });
});

afterEach(() => {
	vi.useRealTimers();
});

async function settle() {
	await act(() => vi.advanceTimersByTimeAsync(0));
}

describe('InboxPage', () => {
	it('lists the tasks waiting on the owner, waiting for approval, ready to merge and in review, with their fields', async () => {
		render(InboxPage, { load: loader(FULL), now: () => NOW, refreshMs: REFRESH });
		await settle();

		const waiting = screen.getByRole('region', { name: 'Waiting on you' });
		expect(within(waiting).getByRole('heading', { level: 2 }).textContent).toMatch(/Waiting on you\s*2/);
		const rows = within(waiting).getAllByRole('listitem');
		expect(rows.map((r) => within(r).getByRole('link').textContent)).toEqual(['Answer me', 'Second']);
		expect(within(rows[0]).getByRole('link').getAttribute('href')).toBe('/tasks/7');
		expect([...rows[0].querySelectorAll('.chip')].map((c) => c.textContent)).toEqual([
			'hollingsworth',
			'ops',
			'codex',
			'local'
		]);
		expect(rows[0].querySelector('time')?.textContent).toBe('1h ago');
		expect(rows[0].querySelector('time')?.getAttribute('datetime')).toBe('2026-12-06T11:00:00Z');
		expect(rows[0].querySelector('time')?.getAttribute('title')).toBe('Dec 6, 2026, 11:00 UTC');
		expect(rows[1].querySelector('time')?.textContent).toBe('2d ago');
		expect([...rows[1].querySelectorAll('.chip')].map((c) => c.textContent)).toEqual(['gordon', 'do', 'cluster triage']);

		const ready = screen.getByRole('region', { name: 'Ready to merge' });
		expect(ready.classList.contains('ready-to-merge')).toBe(true);
		expect(within(ready).getByRole('heading', { level: 2 }).textContent).toMatch(/Ready to merge\s*1/);
		expect(within(ready).getByRole('listitem').querySelector('a')?.getAttribute('href')).toBe('/tasks/6');
		const pr = within(ready).getByRole('link', { name: 'sperano/gordon#66' });
		expect(pr.getAttribute('href')).toBe('https://github.com/sperano/gordon/pull/66');
		expect(pr.getAttribute('target')).toBe('_blank');
		expect(pr.getAttribute('rel')).toBe('noopener noreferrer');
		expect(pr.classList.contains('merged')).toBe(true);
		expect(screen.getAllByRole('link', { name: /#\d+$/ })).toEqual([pr]);

		const regions = screen.getAllByRole('region').map((r) => r.getAttribute('aria-label'));
		expect(regions).toEqual(['Waiting on you', 'Waiting for approval', 'Ready to merge', 'In review']);
		const approval = screen.getByRole('region', { name: 'Waiting for approval' });
		expect(approval.classList.contains('needs-approval')).toBe(true);
		expect(within(approval).getByRole('heading', { level: 2 }).textContent).toMatch(/Waiting for approval\s*1/);
		const approvalRow = within(approval).getByRole('listitem');
		expect(within(approvalRow).getByRole('link').getAttribute('href')).toBe('/tasks/5');
		expect(within(approvalRow).getByRole('link').textContent).toBe('Approve me');
		expect([...approvalRow.querySelectorAll('.chip')].map((c) => c.textContent)).toEqual(['gordon', 'do', 'claude-opus']);

		const review = screen.getByRole('region', { name: 'In review' });
		const reviewRow = within(review).getByRole('listitem');
		expect(within(reviewRow).getByRole('link').getAttribute('href')).toBe('/tasks/9');
		expect([...reviewRow.querySelectorAll('.chip')].map((c) => c.textContent)).toEqual([
			'gordon',
			'do',
			'effort high',
			'manual steps'
		]);
		expect(document.title).toBe('(5) gordon');
	});

	it('lists a task whose plan waits for approval beside the proposed subtasks, marked plan, and counts it', async () => {
		const plan = task({ id: '4', title: 'Approve my plan', status: 'BACKLOG', planAwaitingApproval: true });
		render(InboxPage, {
			load: loader({ ...FULL, awaitingApproval: [...FULL.awaitingApproval, plan] }),
			now: () => NOW,
			refreshMs: REFRESH
		});
		await settle();

		const approval = screen.getByRole('region', { name: 'Waiting for approval' });
		expect(within(approval).getByRole('heading', { level: 2 }).textContent).toMatch(/Waiting for approval\s*2/);
		const rows = within(approval).getAllByRole('listitem');
		expect(rows.map((r) => within(r).getByRole('link').textContent)).toEqual(['Approve me', 'Approve my plan']);
		expect(within(rows[1]).getByRole('link').getAttribute('href')).toBe('/tasks/4');
		expect([...rows[0].querySelectorAll('.chip')].map((c) => c.textContent)).toEqual(['gordon', 'do', 'claude-opus']);
		expect([...rows[1].querySelectorAll('.chip')].map((c) => c.textContent)).toEqual(['gordon', 'do', 'plan']);
		expect(rows[1].querySelector('.chip.attention')?.textContent).toBe('plan');
		expect(document.title).toBe('(6) gordon');
	});

	it('lists a limited account in use with its windows still active and what to do', async () => {
		const accounts = [
			account({
				windows: [
					limitWindow({ type: 'five_hour', resetsAt: '2026-12-08T20:30:00Z', resetKnown: false }),
					limitWindow({ active: false })
				]
			}),
			account({ credential: 'codex-oauth', runner: 'codex' }),
			account({ credential: 'spare', runner: 'claude-code', state: 'INACTIVE', windows: [limitWindow({ active: false })] }),
			account({ credential: 'none', state: 'UNKNOWN', windows: [] })
		];
		render(InboxPage, { load: loader({ ...FULL, accounts }), now: () => NOW, refreshMs: REFRESH });
		await settle();

		const limited = screen.getByRole('region', { name: 'Limited accounts' });
		expect(within(limited).getByRole('heading', { level: 2 }).textContent).toMatch(/Limited accounts\s*2/);
		const rows = within(limited).getAllByRole('listitem');
		expect(rows.map((r) => r.querySelector('.name')?.textContent)).toEqual(['Claude', 'ChatGPT']);
		expect([...rows[0].querySelectorAll('.chip')].map((c) => c.textContent)).toEqual([
			'5 h until about Tue 20:30 UTC'
		]);
		expect(rows[0].querySelector('.remedy')?.textContent).toBe(
			'Switch the Claude subscription (just kelos-claude-use primary|secondary) or wait for the reset.'
		);
		expect([...rows[1].querySelectorAll('.chip')].map((c) => c.textContent)).toEqual(['weekly until Thu 09:00 UTC']);
		expect(rows[1].querySelector('.remedy')?.textContent).toBe('Wait for the reset.');
		expect(document.title).toBe('(7) gordon');
	});

	it('shows no account section when no account in use is limited', async () => {
		const accounts = [
			account({ state: 'INACTIVE', windows: [limitWindow({ active: false })] }),
			account({ credential: 'codex-oauth', runner: 'codex', state: 'UNKNOWN', windows: [] })
		];
		render(InboxPage, { load: loader({ ...FULL, accounts }), now: () => NOW, refreshMs: REFRESH });
		await settle();
		expect(screen.queryByRole('region', { name: 'Limited accounts' })).toBeNull();
		expect(document.title).toBe('(5) gordon');
	});

	it('moves the focus across the sections with the arrow keys and j/k', async () => {
		render(InboxPage, { load: loader(FULL), now: () => NOW, refreshMs: REFRESH });
		await settle();
		const focused = () => document.activeElement?.textContent;

		await fireEvent.keyDown(window, { key: 'ArrowDown' });
		expect(focused()).toBe('Answer me');
		await fireEvent.keyDown(document.activeElement!, { key: 'j' });
		expect(focused()).toBe('Second');
		await fireEvent.keyDown(document.activeElement!, { key: 'ArrowDown' });
		expect(focused()).toBe('Approve me');
		await fireEvent.keyDown(document.activeElement!, { key: 'ArrowDown' });
		expect(focused()).toBe('Ready now');
		await fireEvent.keyDown(document.activeElement!, { key: 'End' });
		expect(focused()).toBe('Merge me');
		await fireEvent.keyDown(document.activeElement!, { key: 'k' });
		expect(focused()).toBe('Ready now');
		expect(screen.getByText(/move between tasks/).textContent).toBe('↑ ↓ or j k move between tasks, Enter opens one.');
	});

	it('enters the inbox at its last task with ArrowUp', async () => {
		render(InboxPage, { load: loader(FULL), now: () => NOW, refreshMs: REFRESH });
		await settle();
		await fireEvent.keyDown(window, { key: 'ArrowUp' });
		expect(document.activeElement?.textContent).toBe('Merge me');
	});

	it('goes on from the removed task\'s neighbour when a refresh removes the focused one', async () => {
		const closed = { ...FULL, waitingOnYou: [FULL.waitingOnYou[0]] };
		render(InboxPage, { load: loader(FULL, closed), now: () => NOW, refreshMs: REFRESH });
		await settle();
		screen.getByRole('link', { name: 'Second' }).focus();
		await act(() => vi.advanceTimersByTimeAsync(REFRESH));
		expect(screen.queryByRole('link', { name: 'Second' })).toBeNull();
		await fireEvent.keyDown(window, { key: 'ArrowDown' });
		expect(document.activeElement?.textContent).toBe('Approve me');
	});

	it('enters at the first task when the focus left a task before a refresh removed it', async () => {
		const closed = { ...FULL, waitingOnYou: [FULL.waitingOnYou[0]] };
		render(InboxPage, { load: loader(FULL, closed), now: () => NOW, refreshMs: REFRESH });
		await settle();
		const link = screen.getByRole('link', { name: 'Second' });
		link.focus();
		link.blur();
		await act(() => vi.advanceTimersByTimeAsync(REFRESH));
		expect(screen.queryByRole('link', { name: 'Second' })).toBeNull();
		await fireEvent.keyDown(window, { key: 'ArrowDown' });
		expect(document.activeElement?.textContent).toBe('Answer me');
	});

	it('lists the chats with unread answers, each linking its chat, and counts them in the title', async () => {
		const chats = [
			unreadChat({ task: '41', kind: 'GLOBAL_CHAT', project: null, title: 'Global chat', unread: 1 }),
			unreadChat()
		];
		render(InboxPage, { load: loader({ ...FULL, unreadChats: chats }), now: () => NOW, refreshMs: REFRESH });
		await settle();
		const rows = within(screen.getByRole('region', { name: 'Unread chat answers' })).getAllByRole('listitem');
		expect(rows.map((r) => r.querySelector('a')?.getAttribute('href'))).toEqual(['/chat', '/chat/sillage']);
		expect(rows.map((r) => r.textContent?.replace(/\s+/g, ' ').trim())).toEqual([
			'Global chat 1 new answer 30m ago',
			'sillage chat 2 new answers 30m ago'
		]);
		expect(document.title).toBe('(7) gordon');
	});

	it('says when nothing needs the owner', async () => {
		render(InboxPage, {
			load: loader({ waitingOnYou: [], awaitingApproval: [], readyToMerge: [], review: [], unreadChats: [], accounts: [] }),
			now: () => NOW,
			refreshMs: REFRESH
		});
		expect(screen.getByText('Reading the inbox…')).toBeTruthy();
		await settle();
		expect(screen.getByText('Nothing is waiting on you.')).toBeTruthy();
		expect(screen.getByText('Nothing waits for your approval.')).toBeTruthy();
		expect(screen.getByText('No pull request is ready to merge.')).toBeTruthy();
		expect(screen.getByText('No pull request waits for your review.')).toBeTruthy();
		expect(screen.queryByRole('region', { name: 'Unread chat answers' })).toBeNull();
		expect(screen.queryByText('Reading the inbox…')).toBeNull();
		expect(document.title).toBe('gordon');
	});

	it('shows the error of a failed first read', async () => {
		render(InboxPage, { load: loader(new Error('database unavailable')), now: () => NOW, refreshMs: REFRESH });
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('Could not read the inbox: database unavailable');
		expect(screen.queryByRole('region')).toBeNull();
		expect(screen.queryByText('Reading the inbox…')).toBeNull();
	});

	it('reads again on each interval, keeps the last answer under an error and clears the error once read', async () => {
		const updated: InboxData = { waitingOnYou: [], awaitingApproval: [], readyToMerge: [], review: FULL.review, unreadChats: [], accounts: [] };
		const load = loader(FULL, new Error('Gordon is unreachable'), updated);
		render(InboxPage, { load, now: () => NOW, refreshMs: REFRESH });
		await settle();
		expect(load).toHaveBeenCalledTimes(1);

		await act(() => vi.advanceTimersByTimeAsync(REFRESH));
		expect(load).toHaveBeenCalledTimes(2);
		expect(screen.getByRole('alert').textContent).toBe('Could not read the inbox: Gordon is unreachable');
		expect(within(screen.getByRole('region', { name: 'Waiting on you' })).getAllByRole('listitem')).toHaveLength(2);

		await act(() => vi.advanceTimersByTimeAsync(REFRESH));
		expect(load).toHaveBeenCalledTimes(3);
		expect(screen.queryByRole('alert')).toBeNull();
		expect(screen.getByText('Nothing is waiting on you.')).toBeTruthy();
		expect(document.title).toBe('(1) gordon');
	});

	it('measures the ages against the clock of the last read', async () => {
		let clock = NOW;
		render(InboxPage, { load: loader(FULL), now: () => clock, refreshMs: REFRESH });
		await settle();
		expect(screen.getAllByRole('listitem')[0].querySelector('time')?.textContent).toBe('1h ago');
		clock = NOW + 2 * 60 * 60 * 1000;
		await act(() => vi.advanceTimersByTimeAsync(REFRESH));
		expect(screen.getAllByRole('listitem')[0].querySelector('time')?.textContent).toBe('3h ago');
	});

	it('skips the reads of a hidden tab and reads again when it is shown', async () => {
		const load = loader(FULL);
		render(InboxPage, { load, now: () => NOW, refreshMs: REFRESH });
		await settle();
		setVisibility('hidden');
		await act(() => vi.advanceTimersByTimeAsync(3 * REFRESH));
		expect(load).toHaveBeenCalledTimes(1);
		await act(() => setVisibility('visible'));
		await settle();
		expect(load).toHaveBeenCalledTimes(2);
	});

	it('does not start a read while one is under way', async () => {
		let release: (value: InboxData) => void = () => {};
		const load = vi.fn(() => new Promise<InboxData>((resolve) => (release = resolve)));
		render(InboxPage, { load, now: () => NOW, refreshMs: REFRESH });
		await act(() => vi.advanceTimersByTimeAsync(2 * REFRESH));
		expect(load).toHaveBeenCalledTimes(1);
		await act(() => release(FULL));
		await act(() => vi.advanceTimersByTimeAsync(REFRESH));
		expect(load).toHaveBeenCalledTimes(2);
	});

	it('stops reading and restores the title once unmounted', async () => {
		const load = loader(FULL);
		const { unmount } = render(InboxPage, { load, now: () => NOW, refreshMs: REFRESH });
		await settle();
		expect(document.title).toBe('(5) gordon');
		unmount();
		expect(document.title).toBe(inboxTitle(undefined));
		await vi.advanceTimersByTimeAsync(3 * REFRESH);
		setVisibility('visible');
		expect(load).toHaveBeenCalledTimes(1);
	});
});
