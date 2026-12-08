import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { ApiError } from './api';
import NewProjectPage from './NewProjectPage.svelte';
import type { NewProjectOptions } from './newproject';
import { fakeApi, OPTIONS } from './newproject.fixture';
import { keys } from './newtask.fixture';

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

async function mount(options: NewProjectOptions = OPTIONS) {
	const fake = fakeApi(options);
	render(NewProjectPage, { api: fake.api, newKey: keys() });
	await settle();
	return fake;
}

function field<T extends HTMLElement = HTMLInputElement>(name: string | RegExp): T {
	return screen.getByLabelText<T>(name);
}

function button(name: string): HTMLButtonElement {
	return screen.getByRole<HTMLButtonElement>('button', { name });
}

async function type(name: string | RegExp, value: string) {
	await fireEvent.input(field(name), { target: { value } });
}

/** Fills a new private repository, courge. */
async function fillNew() {
	await type('Repository name', 'courge');
	await fireEvent.click(screen.getByRole('radio', { name: 'private' }));
	await fireEvent.change(field<HTMLSelectElement>('License'), { target: { value: 'mit' } });
}

describe('NewProjectForm', () => {
	it('opens on a new repository with nothing picked and the name focused', async () => {
		await mount();
		expect(document.activeElement).toBe(field('Repository name'));
		expect(screen.getByRole<HTMLInputElement>('radio', { name: 'New: create it' }).checked).toBe(true);
		expect(screen.getByRole<HTMLInputElement>('radio', { name: 'private' }).checked).toBe(false);
		expect(screen.getByRole<HTMLInputElement>('radio', { name: 'public' }).checked).toBe(false);
		expect(field<HTMLSelectElement>('License').value).toBe('');
		expect([...field<HTMLSelectElement>('License').options].map((o) => o.textContent)).toEqual(['Pick one', 'gpl-3.0', 'mit', 'apache-2.0', 'none']);
		expect([...field<HTMLSelectElement>('Parent project').options].map((o) => o.textContent)).toEqual([
			'None: a top-level project',
			'hollingsworth',
			'gordon'
		]);
		const configs = screen.getByRole('group', { name: 'AgentConfigs' });
		expect(within(configs).getAllByRole('checkbox').map((c) => c.parentElement!.textContent!.trim())).toEqual(['go-service', 'homelab', 'rust', 'web']);
		expect(screen.queryByRole('checkbox', { name: /Detect them/ })).toBeNull();
		expect(screen.getByRole('form', { name: 'New project' }).textContent).toContain('Nothing is created on GitHub or in the cluster before you merge it.');
	});

	it('names the repository as it is typed', async () => {
		await mount();
		await type('Repository name', 'courge');
		expect(screen.getByText('sperano/courge')).toBeTruthy();
	});

	it('starts the onboarding of a new repository with every answer', async () => {
		const { sent } = await mount();
		await fillNew();
		await type('Description', 'A squash');
		await type('Project title', 'Courge');
		await fireEvent.change(field<HTMLSelectElement>('Parent project'), { target: { value: 'gordon' } });
		await fireEvent.click(screen.getByRole('checkbox', { name: 'web' }));
		await fireEvent.click(screen.getByRole('checkbox', { name: 'go-service' }));
		await type('Others, not checked here', 'haskell');
		expect(screen.getByText(/They layer in this order: web, go-service, haskell\./)).toBeTruthy();
		await type('Check names, one a line', 'test\nlint');
		await fireEvent.click(button('Start onboarding'));
		await settle();
		expect(sent).toHaveLength(1);
		expect(sent[0]).toMatchObject({ key: 'k1', start: true });
		expect(sent[0].draft).toMatchObject({
			name: 'courge',
			existing: false,
			visibility: 'private',
			license: 'mit',
			description: 'A squash',
			title: 'Courge',
			parent: 'gordon',
			agentConfigs: ['web', 'go-service'],
			otherConfigs: 'haskell',
			ciChecks: 'test\nlint'
		});
		const status = screen.getByRole('status');
		expect(status.textContent).toContain('The task “Onboard sperano/courge” is on its way to hollingsworth');
		expect(within(status).getByRole('link', { name: "Open hollingsworth's board" }).getAttribute('href')).toBe('/board/hollingsworth');
		// The form is empty again, for another project.
		expect(field('Repository name').value).toBe('');
		expect(document.activeElement).toBe(field('Repository name'));
	});

	it('keeps every field read-only while the onboarding is sent', async () => {
		const { api } = await mount();
		await fillNew();
		let answer!: () => void;
		vi.mocked(api.onboard).mockImplementationOnce(
			() => new Promise((resolve) => (answer = () => resolve({ project: 'hollingsworth', command: 'create-task', duplicate: false })))
		);
		await fireEvent.click(button('Start onboarding'));
		const form = screen.getByRole('form', { name: 'New project' });
		const controls = [...form.querySelectorAll<HTMLInputElement>('input, select, textarea')];
		expect(controls.length).toBeGreaterThan(0);
		expect(controls.filter((c) => !c.disabled).map((c) => c.id || c.name)).toEqual([]);
		answer();
		await settle();
		expect(controls.filter((c) => c.isConnected && c.disabled).map((c) => c.id || c.name)).toEqual([]);
		expect(field('Repository name').value).toBe('');
		expect(document.activeElement).toBe(field('Repository name'));
	});

	it('sends the next onboarding under a fresh key', async () => {
		const { api, sent } = await mount();
		await fillNew();
		await fireEvent.click(button('Start onboarding'));
		await settle();
		await type('Repository name', 'potiron');
		await fireEvent.click(screen.getByRole('radio', { name: 'public' }));
		await fireEvent.change(field<HTMLSelectElement>('License'), { target: { value: 'none' } });
		await fireEvent.click(button('Start onboarding'));
		await settle();
		expect(vi.mocked(api.onboard).mock.calls.map((c) => c[1])).toEqual(['k1', 'k2']);
		expect(sent.map((s) => s.draft.name)).toEqual(['courge', 'potiron']);
	});

	it('saves the onboarding for later without starting it', async () => {
		const { sent } = await mount();
		await fillNew();
		await fireEvent.click(button('Save for later'));
		await settle();
		expect(sent.map((s) => s.start)).toEqual([false]);
		expect(screen.getByRole('status').textContent).toContain('it waits in the backlog until you start it');
	});

	it('adopts an existing repository: no visibility or license, the lists left to the onboarding', async () => {
		const { sent } = await mount();
		await type('Repository name', 'courge');
		await fireEvent.click(screen.getByRole('radio', { name: 'Existing: adopt it as it is' }));
		expect(screen.queryByRole('group', { name: 'Visibility' })).toBeNull();
		expect(screen.queryByLabelText('License')).toBeNull();
		expect(screen.queryByLabelText('Description')).toBeNull();
		expect(screen.getByText(/Gordon cannot tell from here whether/)).toBeTruthy();
		expect(screen.getByRole<HTMLInputElement>('checkbox', { name: "Detect them from the repository's files" }).checked).toBe(true);
		expect(screen.getByRole<HTMLInputElement>('checkbox', { name: "Take the checks of the repository's latest pull request" }).checked).toBe(true);
		expect(screen.queryByRole('checkbox', { name: 'web' })).toBeNull();
		expect(screen.queryByLabelText('Check names, one a line')).toBeNull();
		await fireEvent.click(button('Start onboarding'));
		await settle();
		expect(sent[0].draft).toMatchObject({ name: 'courge', existing: true, detectConfigs: true, detectChecks: true });
	});

	it('lets an existing repository name its own lists', async () => {
		await mount();
		await fireEvent.click(screen.getByRole('radio', { name: 'Existing: adopt it as it is' }));
		await fireEvent.click(screen.getByRole('checkbox', { name: "Detect them from the repository's files" }));
		expect(screen.getByRole('checkbox', { name: 'web' })).toBeTruthy();
		await fireEvent.click(screen.getByRole('checkbox', { name: "Take the checks of the repository's latest pull request" }));
		expect(field('Check names, one a line')).toBeTruthy();
	});

	it('shows what is missing beside each field and sends nothing', async () => {
		const { sent } = await mount();
		await type('Repository name', 'Courge');
		await fireEvent.click(button('Start onboarding'));
		await settle();
		expect(sent).toEqual([]);
		const name = field('Repository name');
		expect(name.getAttribute('aria-invalid')).toBe('true');
		expect(document.getElementById(name.getAttribute('aria-describedby')!)!.textContent).toMatch(/^Give a name of 1 to 63 characters/);
		const visibility = screen.getByRole('group', { name: 'Visibility' });
		expect(document.getElementById(visibility.getAttribute('aria-describedby')!)!.textContent).toBe(
			'Pick a visibility: a new repository has no default.'
		);
		const license = field('License');
		expect(document.getElementById(license.getAttribute('aria-describedby')!)!.textContent).toBe(
			'Pick a license: a new repository has no default.'
		);
		expect(screen.getAllByRole('alert')).toHaveLength(3);
	});

	it('puts Gordon\'s refusal beside its field, and retries under the same key', async () => {
		const { api, sent } = await mount();
		vi.mocked(api.onboard).mockRejectedValueOnce(
			new ApiError('invalid new project: name "courge" is already onboarded (project courge, repository sperano/Courge)')
		);
		await fillNew();
		await fireEvent.click(button('Start onboarding'));
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('name "courge" is already onboarded (project courge, repository sperano/Courge)');
		expect(field('Repository name').value).toBe('courge');
		vi.mocked(api.onboard).mockRejectedValueOnce(new ApiError('database unavailable'));
		await fireEvent.click(button('Start onboarding'));
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('Could not start the onboarding: database unavailable');
		await fireEvent.click(button('Start onboarding'));
		await settle();
		expect(vi.mocked(api.onboard).mock.calls.map((c) => c[1])).toEqual(['k1', 'k1', 'k1']);
		expect(sent).toHaveLength(1);
		expect(screen.queryByRole('alert')).toBeNull();
	});

	it('leaves the project itself out of its parents', async () => {
		await mount();
		await type('Repository name', 'gordon');
		expect([...field<HTMLSelectElement>('Parent project').options].map((o) => o.value)).toEqual(['', 'hollingsworth']);
	});

	it('says the form is off when the deployment names no onboarding project', async () => {
		await mount({ ...OPTIONS, project: null });
		expect(screen.queryByRole('form')).toBeNull();
		expect(screen.getByText(/The new-project form is off/)).toBeTruthy();
		expect(screen.getByText('GORDON_ONBOARD_PROJECT')).toBeTruthy();
		expect(screen.getByRole('link', { name: 'Back to the settings' }).getAttribute('href')).toBe('/settings');
	});

	it('shows a failed read and reads again on demand', async () => {
		const fake = fakeApi();
		vi.mocked(fake.api.options).mockRejectedValueOnce(new ApiError('database unavailable'));
		render(NewProjectPage, { api: fake.api, newKey: keys() });
		await settle();
		expect(screen.getByRole('alert').textContent).toBe('Could not read what a new project takes: database unavailable');
		await fireEvent.click(button('Try again'));
		await settle();
		expect(screen.getByRole('form', { name: 'New project' })).toBeTruthy();
	});
});
