import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import NewTaskForm from './NewTaskForm.svelte';
import { ASK_FIRST, emptyDraft, SEARCH_DEBOUNCE_MS } from './newtask';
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

function hint(): string | undefined {
	return document.querySelector('.actions .muted')?.textContent?.replace(/\s+/g, ' ').trim();
}

describe('NewTaskForm ask first', () => {
	it('asks a description without a title first, named by its first line', async () => {
		const { created, stored } = mount();
		await fireEvent.input(screen.getByLabelText('Description'), { target: { value: "let's translate gordon\nto italian" } });
		await fireEvent.click(screen.getByRole('button', { name: 'Ask first' }));
		await settle();
		expect(created.map((c) => [c.draft.title, c.draft.description, c.send])).toEqual([
			['', "let's translate gordon\nto italian", ASK_FIRST]
		]);
		expect(stored).toEqual([{ key: 'k1', title: "let's translate gordon", branch: false }]);
		expect(screen.getByRole('status').textContent).toContain(
			"“let's translate gordon” is on its way to gordon: its ask session answers it or proposes a plan."
		);
	});

	it('says what asking first does, beside the send button', () => {
		mount();
		expect(hint()).toBe(
			"Ask now sends the description (the title without one) to gordon's ask session. Ctrl+Enter does the same. " +
				"Ask first saves a do task and sends its text (the description, else the title) to gordon's ask session, " +
				'which answers it or proposes a plan of subtasks for you to approve.'
		);
	});

	it('sends nothing without a text', async () => {
		const { created } = mount();
		await fireEvent.click(screen.getByRole('button', { name: 'Ask first' }));
		await settle();
		expect(created).toEqual([]);
		expect(screen.getByRole('alert').textContent).toBe('Write what to ask: a title or a description.');
	});

	it('is not offered in a project without an ask lane', () => {
		mount('wiki');
		expect(screen.queryByRole('button', { name: 'Ask first' })).toBeNull();
		expect(hint()).toBe('Do now starts claude-opus on the task. Ctrl+Enter does the same.');
	});
});
