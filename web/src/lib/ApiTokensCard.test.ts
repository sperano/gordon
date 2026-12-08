import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { ApiError } from './api';
import ApiTokensCard from './ApiTokensCard.svelte';
import type { ApiTokens } from './apitokens';
import { fakeTokensApi, SECRET, tokens } from './apitokens.fixture';

const NOW = Date.parse('2026-12-07T13:00:00Z');

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

async function mount(first: ApiTokens = tokens()) {
	const fake = fakeTokensApi(first);
	render(ApiTokensCard, { api: fake.api, now: () => NOW });
	await settle();
	return fake;
}

function rows(): string[] {
	const list = screen.getByRole('list', { name: 'Tokens' });
	return within(list)
		.getAllByRole('listitem')
		.map((li) => li.textContent!.replace(/\s+/g, ' ').trim());
}

function button(name: string): HTMLButtonElement {
	return screen.getByRole<HTMLButtonElement>('button', { name });
}

describe('ApiTokensCard', () => {
	it('lists the tokens with their state, last use and expiry, never a token', async () => {
		const { api } = await mount();
		expect(api.load).toHaveBeenCalledTimes(1);
		expect(screen.getByRole('heading', { level: 2, name: 'API tokens' })).toBeTruthy();
		expect(rows()).toEqual([
			'laptop active Created 2d ago · last used 1h ago · expires 2027-03-05 Revoke',
			'old phone expired Created 2d ago · last used never · expired 2026-12-01 Revoke'
		]);
		expect(document.body.textContent).not.toContain(SECRET);
		expect(screen.getByRole('region', { name: 'API tokens' }).textContent).toContain('cannot list, mint or revoke tokens');
	});

	it('mints a token and shows it once, then only its row', async () => {
		const { api } = await mount();
		await fireEvent.input(screen.getByLabelText('Name'), { target: { value: ' tui ' } });
		await fireEvent.input(screen.getByLabelText('Expires after (days)'), { target: { value: '30' } });
		await fireEvent.click(button('Mint token'));
		await settle();
		expect(api.mint).toHaveBeenCalledWith(' tui ', 30);
		const secret = screen.getByLabelText<HTMLInputElement>('Token for tui');
		expect(secret.value).toBe(SECRET);
		expect(secret.readOnly).toBe(true);
		expect(screen.getByText(/It is shown only this once/)).toBeTruthy();
		expect(rows()[0]).toContain('tui active');
		expect(screen.getByLabelText<HTMLInputElement>('Name').value).toBe('');
		expect(screen.getByLabelText<HTMLInputElement>('Expires after (days)').value).toBe('90');
		await fireEvent.click(button('I have copied it'));
		expect(screen.queryByLabelText('Token for tui')).toBeNull();
		expect(document.body.textContent).not.toContain(SECRET);
	});

	it('copies the token', async () => {
		const writeText = vi.fn(async () => {});
		Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
		await mount();
		await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'tui' } });
		await fireEvent.click(button('Mint token'));
		await settle();
		await fireEvent.click(button('Copy'));
		await settle();
		expect(writeText).toHaveBeenCalledWith(SECRET);
		expect(screen.getByRole('status').textContent).toBe('copied');
	});

	it('refuses a bad name and expiry beside their fields without sending', async () => {
		const { api } = await mount();
		await fireEvent.input(screen.getByLabelText('Expires after (days)'), { target: { value: '400' } });
		await fireEvent.click(button('Mint token'));
		await settle();
		expect(api.mint).not.toHaveBeenCalled();
		const name = screen.getByLabelText('Name');
		const days = screen.getByLabelText('Expires after (days)');
		expect(name.getAttribute('aria-invalid')).toBe('true');
		expect(document.getElementById(name.getAttribute('aria-describedby')!)!.textContent).toBe(
			'Name the device or client this token is for.'
		);
		expect(document.getElementById(days.getAttribute('aria-describedby')!)!.textContent).toBe(
			'Give a whole number of days from 1 to 365.'
		);
	});

	it('shows Gordon\'s refusal of a mint', async () => {
		const { api } = await mount();
		vi.mocked(api.mint).mockRejectedValueOnce(new ApiError('a live token already has this name: revoke it, or pick another name'));
		await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'laptop' } });
		await fireEvent.click(button('Mint token'));
		await settle();
		expect(screen.getByRole('alert').textContent).toBe(
			'Could not mint the token: a live token already has this name: revoke it, or pick another name'
		);
		expect(screen.queryByLabelText(/Token for/)).toBeNull();
	});

	it('asks before revoking, and keeps the token when told to', async () => {
		const { api } = await mount();
		await fireEvent.click(button('Revoke laptop'));
		expect(screen.getByRole('alert').textContent).toBe('Revoke laptop? Its next request is refused, and its open streams end.');
		await fireEvent.click(button('Keep it'));
		expect(api.revoke).not.toHaveBeenCalled();
		await fireEvent.click(button('Revoke laptop'));
		await fireEvent.click(button('Revoke'));
		await settle();
		expect(api.revoke).toHaveBeenCalledWith('1');
		expect(rows()[0]).toBe('laptop revoked Created 2d ago · last used 1h ago · revoked 30m ago');
		expect(screen.queryByRole('button', { name: 'Revoke laptop' })).toBeNull();
		expect(screen.queryByRole('group', { name: 'Confirm' })).toBeNull();
	});

	it('mints nothing while the deployment serves no token listener', async () => {
		await mount(tokens({ enabled: false, disabledReason: 'API tokens are off: no listener', tokens: [] }));
		expect(screen.queryByRole('form', { name: 'Mint a token' })).toBeNull();
		expect(screen.getByRole('note').textContent).toBe('API tokens are off: no listener');
		expect(screen.getByText('No token yet.')).toBeTruthy();
	});

	it('shows a failed read and reads again on demand', async () => {
		const fake = fakeTokensApi();
		vi.mocked(fake.api.load).mockRejectedValueOnce(new ApiError('database unavailable'));
		render(ApiTokensCard, { api: fake.api, now: () => NOW });
		await settle();
		expect(screen.getByRole('alert').textContent).toContain('Could not read the tokens: database unavailable');
		await fireEvent.click(button('Try again'));
		await settle();
		expect(screen.queryByRole('alert')).toBeNull();
		expect(rows()).toHaveLength(2);
	});
});
