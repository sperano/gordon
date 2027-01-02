import { render, screen, within } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import HelpPage from './HelpPage.svelte';
import { GLOBAL_SHORTCUTS } from './shortcuts';

describe('HelpPage', () => {
	it('links each section from its contents', () => {
		render(HelpPage);
		const contents = screen.getByRole('navigation', { name: 'Help contents' });
		const links = within(contents).getAllByRole('link');
		expect(links.map((a) => a.getAttribute('href'))).toEqual([
			'#tasks',
			'#start',
			'#messages',
			'#quick-add',
			'#plan-now',
			'#pull-requests',
			'#subtasks',
			'#keys'
		]);
		for (const a of links) {
			const target = document.getElementById(a.getAttribute('href')!.slice(1));
			expect(target?.tagName).toBe('H2');
			expect(target?.textContent).toBe(a.textContent);
		}
	});

	it('links the global settings section of the settings page', () => {
		render(HelpPage);
		expect(screen.getByRole('link', { name: 'Global settings' }).getAttribute('href')).toBe('/settings#global');
	});

	it('lists every task status', () => {
		render(HelpPage);
		const terms = [...document.querySelectorAll('#tasks ~ dl')][0].querySelectorAll('dt');
		expect([...terms].map((t) => t.textContent)).toEqual([
			'backlog',
			'queued',
			'running',
			'waiting on you',
			'review',
			'ready to merge',
			'done',
			"won't do"
		]);
	});

	it('describes the starts-after-blockers lane, its snoozed tasks, its cards and the blocked tasks left in their lanes', () => {
		render(HelpPage);
		const paragraph = document.querySelector('#start + p')!;
		expect(paragraph.textContent!.replace(/\s+/g, ' ')).toContain(
			'starts after blockers, the queued tasks another open task blocks or that are snoozed until unblocked: ' +
				"each starts by itself once its blockers are done, its card naming the one it waits for, with Don't start to cancel the queued start. " +
				'A backlog or waiting task another open task blocks stays in its own lane, its card saying what blocks it: nothing starts it but you.'
		);
	});

	it('says what Start when unblocked does, and what happens to a blocked task never started', () => {
		render(HelpPage);
		const item = [...document.querySelectorAll('li')].find((li) => li.textContent?.includes('A task waits for every task blocking it'));
		expect(item?.textContent?.replace(/\s+/g, ' ').trim()).toBe(
			'A task waits for every task blocking it. On a blocked task, Dispatch reads Start when unblocked: it queues the task, ' +
				'which starts by itself once they are done. A blocked task you never started stays where it is when its last ' +
				'blocker is done, and Gordon posts a notice inviting you to start it.'
		);
	});

	it('lists the composer buttons, says what Send to agent does and what Ctrl+Enter sends', () => {
		render(HelpPage);
		const section = document.getElementById('messages')!;
		expect(section.nextElementSibling?.textContent).toBe(
			"The reply box at the bottom of a task's thread sends a message with the button you press:"
		);
		const modes = document.querySelector('#messages ~ dl') as HTMLDListElement;
		expect([...modes.querySelectorAll('dt')].map((t) => t.textContent)).toEqual(['Note', 'Chat', 'Revise', 'Send to agent']);
		const doText = modes.querySelectorAll('dd')[3].textContent?.replace(/\s+/g, ' ').trim();
		expect(doText).toBe(
			'Shown on a started task: its agent runs on the message after the run answering the task, continuing the work (amending the open pull request). A task not started takes none: the stage\'s actions start it.'
		);
		expect(modes.nextElementSibling?.textContent?.replace(/\s+/g, ' ').trim()).toBe(
			'Ctrl+Enter sends with Chat (the filled button), or, in a project without a chat lane, with Revise or Send to agent when the box shows one. Ctrl+Shift+Enter sends with Revise or Send to agent; Shift+Enter alone is a new line. Paste, drop or attach files to attach them to the task.'
		);
		expect(document.body.textContent).not.toMatch(/\*plan|plan mode|read-only in the thread/);
	});

	it('lists the quick-add mode tokens without plan, and says every subtask is a proposal', () => {
		render(HelpPage);
		const table = document.querySelector('#quick-add ~ table') as HTMLTableElement;
		const modeRow = [...table.tBodies[0].rows].find((r) => r.cells[1].textContent?.startsWith('the mode'))!;
		expect([...modeRow.cells[0].querySelectorAll('code')].map((c) => c.textContent)).toEqual(['*do', '*chat']);
		const subtasks = document.querySelector('#subtasks ~ ul')!.querySelector('li')!.textContent?.replace(/\s+/g, ' ').trim();
		expect(subtasks).toBe(
			"An agent may split its task into subtasks. Every subtask is a proposal the owner approves: it waits on the parent's Subtasks page for Approve subtask or Reject. " +
				"Approve all and start approves the ones waiting and starts the parent's chain in one go, so they run in " +
				"their blocked-by order. It is not offered while the task's own plan waits for its decision: the stage stepper's Approve approves the plan, and no subtask button does."
		);
		const asked = document.querySelectorAll('#subtasks ~ ul > li')[1].textContent?.replace(/\s+/g, ' ').trim();
		expect(asked).toBe(
			"A task a chat message files, in any project, goes straight to its project's backlog, related to the chatted task, with no go to wait for; nothing starts it but you. " +
				'One a chat message filed earlier as a proposal of the chatted task still waits for your go (Approve task); approved, it waits in its backlog until you start it.'
		);
	});

	it('says how to plan first and what the owner does with the plan', () => {
		render(HelpPage);
		const [what, then] = [...document.querySelectorAll('#plan-now ~ p')]
			.slice(0, 2)
			.map((p) => p.textContent?.replace(/\s+/g, ' ').trim());
		expect(what).toBe(
			'Not sure what a task takes yet? Write it as free text ("let\'s translate gordon to italian") and press Ctrl+Enter on the quick-add line, or create it at Plan in the new-task form (only in a project with a chat lane). ' +
				'Gordon saves a do task in the backlog, the text as its description (its first line the title when you gave none), and asks the project\'s session for a plan: nothing starts. ' +
				'On the quick-add line, Enter saves the task for later instead and Shift+Enter dispatches it.'
		);
		expect(then).toBe(
			"Then, from the task page's stage stepper, approve the plan (Approve & run, or Approve & queue subtasks for a plan split into subtasks) or keep it for later (Keep for later); " +
				'to ask for changes, write them in the composer and send them with Revise. Once you request changes, these actions hide until the revised plan is ready, and come back if the request is refused, fails or is cancelled.'
		);
	});

	it("names the new-task form's Start at choices, its button, Ctrl+Enter and its run settings", () => {
		render(HelpPage);
		const items = [...document.querySelectorAll('#start ~ ul > li')].map((li) => li.textContent?.replace(/\s+/g, ' ').trim());
		expect(items.find((i) => i?.startsWith('Dispatch:'))).toContain(
			"In the new-task form, Start at picks where the task starts: Draft (saved to the backlog, nothing starts), Plan (the project's session drafts a plan you approve; disabled, with its reason, for an ops task or a project without an ask session) or Run (the agent starts now). The button reads Create, Create & plan or Create & run, and Ctrl+Enter presses it; Enter only adds a line to the idea field. Its Run settings line (kind, agent, effort, cores, memory, account), used by Run or as the plan's defaults, opens the run settings with Change; Local and Auto merge are toggles beside it. The form makes a code task, or an ops task once its kind is ops; a chat task comes from the quick-add line's *chat."
		);
	});

	it('names Dispatch as the task page\'s and the drawer\'s start button, and what a drag does', () => {
		render(HelpPage);
		const items = [...document.querySelectorAll('#start ~ ul > li')].map((li) => li.textContent?.replace(/\s+/g, ' ').trim());
		const dispatch = items.find((i) => i?.startsWith('Dispatch:'));
		expect(dispatch).toContain(
			"Dispatch: the drawer's Dispatch button, or a saved idea's Dispatch button on its card (sends at once: there is no plan to miss); on the task page, the stage stepper's Skip to Run ▸, which shows the run settings (kind, agent, effort, cores, memory, account, Local, Auto merge) to confirm with Start. Dragging a card into the running lane opens its drawer on its resolved settings instead of starting it at once"
		);
	});

	it('says where a saved idea offers Plan', () => {
		render(HelpPage);
		const items = [...document.querySelectorAll('#start ~ ul > li')].map((li) => li.textContent?.replace(/\s+/g, ' ').trim());
		expect(items).toContain(
			"Plan: a saved idea (a do task in the backlog, not archived, deleted or awaiting approval, never planned or with its last planning request cancelled, no plan approved and no run recorded) offers it beside Dispatch on its board card and as Plan this task in its task page's stage stepper (disabled there, with its reason, for an ops task or a project without an ask session), when its project has an ask session; it asks that session for a plan without starting anything. Plan goes once a plan is requested or a start is; while the request is under way the board card offers neither, but the task page keeps Skip to Run until a start is requested, its plan answered or not (a start then supersedes the request)."
		);
	});

	it('lists the keys the app binds, with the list keys', () => {
		render(HelpPage);
		const table = document.querySelector('#keys ~ table') as HTMLTableElement;
		const rows = [...table.tBodies[0].rows].map((r) => [r.cells[0].textContent, r.cells[1].textContent]);
		expect(rows.slice(0, GLOBAL_SHORTCUTS.length)).toEqual(GLOBAL_SHORTCUTS.map((s) => [s.keys, s.does]));
		expect(rows[GLOBAL_SHORTCUTS.length][0]).toBe('ArrowDown / j ArrowUp / k Home End');
		expect(rows.slice(GLOBAL_SHORTCUTS.length + 1, GLOBAL_SHORTCUTS.length + 3)).toEqual([
			['Ctrl/Cmd+Enter', 'Send a reply, a chat message or a description'],
			['Ctrl/Cmd+Shift+Enter', "Send the reply box's Revise or Send to agent"]
		]);
	});
});
