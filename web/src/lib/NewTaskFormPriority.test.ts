import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import NewTaskForm from './NewTaskForm.svelte';
import { emptyDraft, SEARCH_DEBOUNCE_MS } from './newtask';
import { fakeApi, keys, OPTIONS } from './newtask.fixture';

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, SEARCH_DEBOUNCE_MS)));
}

function mount() {
	const { api, created } = fakeApi();
	render(NewTaskForm, {
		options: OPTIONS,
		initial: emptyDraft(OPTIONS, 'gordon'),
		notCarried: [],
		create: api.create,
		loadTasks: api.tasks,
		loadTask: api.task,
		newKey: keys()
	});
	return { created };
}

const priority = () => screen.getByLabelText<HTMLSelectElement>('Priority');

async function writeIdea(text: string) {
	await fireEvent.input(screen.getByLabelText<HTMLTextAreaElement>('Idea'), { target: { value: text } });
}

describe('NewTaskForm priority', () => {
	it('opens at normal, listing every priority lowest first', () => {
		mount();
		expect(priority().value).toBe('NORMAL');
		expect([...priority().options].map((o) => [o.value, o.textContent])).toEqual([
			['LOW', 'low'],
			['NORMAL', 'normal'],
			['HIGH', 'high'],
			['URGENT', 'urgent']
		]);
	});

	it('creates the task with the priority picked', async () => {
		const { created } = mount();
		await writeIdea('Fix the parser');
		await fireEvent.change(priority(), { target: { value: 'URGENT' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Save for later' }));
		await settle();
		expect(created[0].draft).toMatchObject({ priority: 'URGENT' });
	});
});
