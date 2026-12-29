import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import NewTaskForm from './NewTaskForm.svelte';
import { emptyDraft, SEARCH_DEBOUNCE_MS } from './newtask';
import { fakeApi, keys, OPTIONS } from './newtask.fixture';

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, SEARCH_DEBOUNCE_MS)));
}

function mount(project = 'gordon') {
	const { api, created } = fakeApi();
	const stored: { key: string; title: string; branch: boolean }[] = [];
	render(NewTaskForm, {
		options: OPTIONS,
		initial: emptyDraft(OPTIONS, project),
		create: api.create,
		loadTasks: api.tasks,
		loadTask: api.task,
		newKey: keys(),
		oncreated: (_p: string, s: { key: string; title: string; branch: boolean }) => stored.push(s)
	});
	return { created, stored };
}

describe('NewTaskForm Plan Now', () => {
	it('plans the idea now, named by its first line, starting nothing', async () => {
		const { created, stored } = mount();
		await fireEvent.input(screen.getByLabelText('Idea'), { target: { value: "let's translate gordon\nto italian" } });
		await fireEvent.click(screen.getByRole('button', { name: /^Plan Now/ }));
		await settle();
		expect(created.map((c) => [c.draft.title, c.draft.description, c.send])).toEqual([
			['', "let's translate gordon\nto italian", 'plan-now']
		]);
		expect(stored).toEqual([{ key: 'k1', title: "let's translate gordon", branch: false }]);
		expect(screen.getByRole('status').textContent).toContain(
			"“let's translate gordon” is on its way to gordon: its project Session drafts a plan for you to review."
		);
	});

	it('plans now on Ctrl+Enter from the idea field', async () => {
		const { created } = mount();
		await fireEvent.input(screen.getByLabelText('Idea'), { target: { value: 'Fix it' } });
		await fireEvent.keyDown(screen.getByLabelText('Idea'), { key: 'Enter', ctrlKey: true });
		await settle();
		expect(created.map((c) => c.send)).toEqual(['plan-now']);
	});

	it('names the button Plan Now without a visible shortcut, keeping it keyboard-discoverable', () => {
		mount();
		const button = screen.getByRole('button', { name: 'Plan Now' });
		expect(within(button).queryByText('Ctrl')).toBeNull();
		expect(button.querySelector('kbd')).toBeNull();
		expect(button.getAttribute('aria-keyshortcuts')).toBe('Control+Enter Meta+Enter');
	});

	it('plans nothing, silently, on Ctrl+Enter without an idea', async () => {
		const { created } = mount();
		await fireEvent.keyDown(screen.getByLabelText('Idea'), { key: 'Enter', ctrlKey: true });
		await settle();
		expect(created).toEqual([]);
		expect(screen.queryByRole('alert')).toBeNull();
		expect(screen.queryByText('Write the idea.')).toBeNull();
	});

	it('is unavailable, with its reason beside it, in a project without an ask lane', () => {
		mount('wiki');
		const button = screen.getByRole<HTMLButtonElement>('button', { name: /^Plan Now/ });
		expect(button.disabled).toBe(true);
		// The idea is blank too: the chat lane, checked first, is the reason shown.
		expect(screen.getByText('wiki has no chat lane: Plan Now needs one.')).toBeTruthy();
		expect(screen.queryByText('Write the idea.')).toBeNull();
	});
});
