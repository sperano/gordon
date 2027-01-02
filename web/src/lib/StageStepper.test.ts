import { cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { ROW_COMMANDS, type RowCommandSpec } from './commands';
import StageStepper from './StageStepper.svelte';
import type { Step } from './stage';
import type { StageAction, StageActions } from './stageactions';

const CANCEL = ROW_COMMANDS.find((c) => c.command === 'cancelTask') as RowCommandSpec;
const REREVIEW = ROW_COMMANDS.find((c) => c.command === 'rereview') as RowCommandSpec;

const STEPS: Step[] = [
	{ stage: 'DRAFT', label: 'Draft', state: 'done', detail: '', tone: 'accent' },
	{ stage: 'PLAN', label: 'Plan', state: 'skipped', detail: '', tone: 'accent' },
	{ stage: 'RUN', label: 'Run 1 · 12 min', state: 'current', detail: 'queued', tone: 'running' },
	{ stage: 'REVIEW', label: 'Review', state: 'upcoming', detail: '', tone: 'accent' },
	{ stage: 'DONE', label: 'Done', state: 'upcoming', detail: '', tone: 'accent' }
];

const LIVE_LOG: StageAction = { kind: 'liveLog', label: 'Live log', hint: 'Scroll' };
const STOP: StageAction = { kind: 'stopRun', label: 'Stop run', hint: CANCEL.hint, danger: true, command: CANCEL };
const PLAN_OFF: StageAction = { kind: 'plan', label: 'Plan this task', hint: 'Plan', primary: true, disabled: 'No ask lane.' };
const SKIP: StageAction = { kind: 'skipToRun', label: 'Skip to Run ▸', hint: 'Skip' };
const RE: StageAction = { kind: 'command', label: 'Re-review', hint: REREVIEW.hint, command: REREVIEW };
const COMPARE: StageAction = { kind: 'compare', label: 'Compare revisions', hint: 'Compare', disabled: 'Only one revision so far.' };
const PR: StageAction = { kind: 'pullRequest', label: 'sperano/gordon#7', hint: 'Open', href: 'https://github.com/sperano/gordon/pull/7' };

function setup(actions: StageActions, busy: string[] = [], steps = STEPS) {
	const onaction = vi.fn();
	render(StageStepper, { steps, actions, busy: new Set(busy), onaction });
	return { onaction };
}

describe('StageStepper', () => {
	it('draws each step, the current one marked, a skipped one said so', () => {
		setup({ main: [], more: [] });
		const items = within(screen.getByRole('list', { name: 'Stages' })).getAllByRole('listitem');
		expect(items.map((i) => i.textContent?.replace(/\s+/g, ' ').trim())).toEqual([
			'Draft',
			'Plan (skipped)',
			'Run 1 · 12 min · queued',
			'Review',
			'Done'
		]);
		expect(items.map((i) => i.getAttribute('aria-current'))).toEqual([null, null, 'step', null, null]);
		expect(items[2].classList.contains('tone-running')).toBe(true);
		expect(items[1].classList.contains('skipped')).toBe(true);
		expect(screen.queryByRole('group', { name: 'Next step' })).toBeNull();
	});

	it('sends an action at once, and asks first for one whose command asks', async () => {
		const { onaction } = setup({ main: [LIVE_LOG, STOP], more: [] });
		const next = screen.getByRole('group', { name: 'Next step' });
		await fireEvent.click(within(next).getByRole('button', { name: 'Live log' }));
		expect(onaction).toHaveBeenCalledWith(LIVE_LOG);
		const stop = within(next).getByRole('button', { name: 'Stop run' });
		expect(stop.classList.contains('danger')).toBe(true);
		expect(stop.getAttribute('title')).toBe(CANCEL.hint);
		await fireEvent.click(stop);
		expect(onaction).toHaveBeenCalledTimes(1);
		const confirm = screen.getByRole('group', { name: 'Confirm' });
		expect(within(confirm).getByRole('alert').textContent).toBe(CANCEL.confirm);
		await fireEvent.click(within(confirm).getByRole('button', { name: 'Stop run' }));
		expect(onaction).toHaveBeenLastCalledWith(STOP);
		expect(screen.queryByRole('group', { name: 'Confirm' })).toBeNull();
	});

	it('drops the question once its action is no longer offered, sending nothing', async () => {
		const onaction = vi.fn();
		const { rerender } = render(StageStepper, { steps: STEPS, actions: { main: [LIVE_LOG, STOP], more: [] }, onaction });
		await fireEvent.click(screen.getByRole('button', { name: 'Stop run' }));
		expect(screen.getByRole('group', { name: 'Confirm' })).toBeTruthy();
		await rerender({ steps: STEPS, actions: { main: [LIVE_LOG], more: [] }, onaction });
		expect(screen.queryByRole('group', { name: 'Confirm' })).toBeNull();
		expect(onaction).not.toHaveBeenCalled();
	});

	it('keeps the question while its action is still offered, redrawn', async () => {
		const onaction = vi.fn();
		const { rerender } = render(StageStepper, { steps: STEPS, actions: { main: [LIVE_LOG, STOP], more: [] }, onaction });
		await fireEvent.click(screen.getByRole('button', { name: 'Stop run' }));
		await rerender({ steps: STEPS, actions: { main: [{ ...STOP }], more: [RE] }, onaction });
		await fireEvent.click(within(screen.getByRole('group', { name: 'Confirm' })).getByRole('button', { name: 'Stop run' }));
		expect(onaction).toHaveBeenCalledWith(STOP);
	});

	it('keeps the task as is when the question is declined', async () => {
		const { onaction } = setup({ main: [STOP], more: [] });
		await fireEvent.click(screen.getByRole('button', { name: 'Stop run' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Keep as is' }));
		expect(onaction).not.toHaveBeenCalled();
		expect(screen.queryByRole('group', { name: 'Confirm' })).toBeNull();
	});

	it('shows a disabled action with its reason, beside the buttons too', async () => {
		const { onaction } = setup({ main: [PLAN_OFF, SKIP], more: [] });
		const plan = screen.getByRole('button', { name: 'Plan this task' }) as HTMLButtonElement;
		expect(plan.disabled).toBe(true);
		expect(plan.classList.contains('primary')).toBe(true);
		expect(plan.getAttribute('title')).toBe('No ask lane.');
		expect(screen.getByText('No ask lane.').tagName).toBe('P');
		await fireEvent.click(plan);
		expect(onaction).not.toHaveBeenCalled();
		await fireEvent.click(screen.getByRole('button', { name: 'Skip to Run ▸' }));
		expect(onaction).toHaveBeenCalledWith(SKIP);
	});

	it('says a reason two disabled actions share once', () => {
		const changed = 'Plan changed: v3 replaced this revision.';
		const approve: StageAction = { kind: 'approve', label: 'Approve & run', hint: 'Approve', primary: true, disabled: changed };
		const keep: StageAction = { kind: 'keepPlan', label: 'Keep for later', hint: 'Keep', disabled: changed };
		setup({ main: [approve, keep, PLAN_OFF], more: [] });
		expect(document.querySelector('.reasons')?.textContent).toBe(`${changed} No ask lane.`);
	});

	it('links a pull request', () => {
		setup({ main: [PR], more: [] });
		const link = screen.getByRole('link', { name: 'sperano/gordon#7' });
		expect(link.getAttribute('href')).toBe('https://github.com/sperano/gordon/pull/7');
		expect(link.getAttribute('target')).toBe('_blank');
		expect(link.getAttribute('rel')).toBe('noopener noreferrer');
	});

	it('lists the More items, sends the one chosen, and refuses a disabled one', async () => {
		const { onaction } = setup({ main: [], more: [COMPARE, RE] });
		await fireEvent.click(screen.getByRole('button', { name: 'More ▾' }));
		const menu = screen.getByRole('menu', { name: 'More' });
		expect(within(menu).getAllByRole('menuitem').map((i) => i.textContent)).toEqual(['Compare revisions', 'Re-review']);
		const compare = within(menu).getByRole('menuitem', { name: 'Compare revisions' });
		expect(compare.getAttribute('title')).toBe('Only one revision so far.');
		await fireEvent.click(compare);
		expect(onaction).not.toHaveBeenCalled();
		await fireEvent.click(within(menu).getByRole('menuitem', { name: 'Re-review' }));
		expect(onaction).toHaveBeenCalledWith(RE);
	});

	it('asks first for a More item whose command asks', async () => {
		const { onaction } = setup({ main: [], more: [STOP] });
		await fireEvent.click(screen.getByRole('button', { name: 'More ▾' }));
		await fireEvent.click(screen.getByRole('menuitem', { name: 'Stop run' }));
		expect(onaction).not.toHaveBeenCalled();
		await fireEvent.click(within(screen.getByRole('group', { name: 'Confirm' })).getByRole('button', { name: 'Stop run' }));
		expect(onaction).toHaveBeenCalledWith(STOP);
	});

	it('waits on the actions on their way', async () => {
		const { onaction } = setup({ main: [LIVE_LOG, STOP], more: [RE] }, ['Stop run', 'Re-review']);
		expect((screen.getByRole('button', { name: 'Stop run' }) as HTMLButtonElement).disabled).toBe(true);
		expect((screen.getByRole('button', { name: 'Live log' }) as HTMLButtonElement).disabled).toBe(false);
		await fireEvent.click(screen.getByRole('button', { name: 'More ▾' }));
		const re = screen.getByRole('menuitem', { name: 'Re-review' });
		expect(re.getAttribute('title')).toBe('Sending…');
		await fireEvent.click(re);
		expect(onaction).not.toHaveBeenCalled();
	});

	it('opens a reached Draft or Plan step, and no other step', async () => {
		const steps: Step[] = [
			{ stage: 'DRAFT', label: 'Draft', state: 'done', detail: '', tone: 'accent' },
			{ stage: 'PLAN', label: 'Plan · v1 ✓', state: 'done', detail: '', tone: 'accent' },
			{ stage: 'RUN', label: 'Run 1', state: 'current', detail: '', tone: 'accent' },
			{ stage: 'REVIEW', label: 'Review', state: 'upcoming', detail: '', tone: 'accent' },
			{ stage: 'DONE', label: 'Done', state: 'upcoming', detail: '', tone: 'accent' }
		];
		const onstep = vi.fn();
		render(StageStepper, { steps, actions: { main: [], more: [] }, onaction: vi.fn(), onstep });
		const list = screen.getByRole('list', { name: 'Stages' });
		expect(within(list).getAllByRole('button').map((b) => b.textContent?.trim())).toEqual(['Draft', 'Plan · v1 ✓']);
		const plan = within(list).getByRole('button', { name: 'Plan · v1 ✓' });
		expect(plan.getAttribute('title')).toBe('Read it (read only)');
		await fireEvent.click(plan);
		await fireEvent.click(within(list).getByRole('button', { name: 'Draft' }));
		expect(onstep.mock.calls).toEqual([['PLAN'], ['DRAFT']]);
	});

	it('leaves a skipped Plan step, and every step without onstep, as text', () => {
		const onstep = vi.fn();
		render(StageStepper, { steps: STEPS, actions: { main: [], more: [] }, onaction: vi.fn(), onstep });
		const list = screen.getByRole('list', { name: 'Stages' });
		expect(within(list).getAllByRole('button').map((b) => b.textContent?.trim())).toEqual(['Draft']);
		cleanup();
		setup({ main: [], more: [] });
		expect(within(screen.getByRole('list', { name: 'Stages' })).queryAllByRole('button')).toEqual([]);
	});
});
