import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { ApiError } from './api';
import ApiTokensCard from './ApiTokensCard.svelte';
import type { ApiTokens } from './apitokens';
import { fakeTokensApi, SECRET, token, tokens } from './apitokens.fixture';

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
		const first = within(screen.getByRole('list', { name: 'Tokens' })).getAllByRole('listitem')[0];
		expect([...first.querySelectorAll('time')].map((t) => t.getAttribute('title'))).toEqual([
			'Dec 5, 2026, 13:00 UTC',
			'Dec 7, 2026, 12:00 UTC',
			'Mar 5, 2027, 13:00 UTC'
		]);
		expect(document.body.textContent).not.toContain(SECRET);
		expect(screen.getByRole('region', { name: 'API tokens' }).textContent).toContain('cannot list, mint or revoke tokens');
	});

	it('names the prefix the API gives', async () => {
		await mount(tokens({ prefix: 'gordon_x_' }));
		const codes = [...screen.getByRole('region', { name: 'API tokens' }).querySelectorAll('p code')].map((c) => c.textContent);
		expect(codes).toEqual(['Authorization: Bearer', 'gordon_x_']);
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
		// The token as a version 4 QR code (33 modules) in its quiet zone.
		const qr = screen.getByRole('img', { name: 'QR code of the token for tui' });
		expect(qr.getAttribute('viewBox')).toBe('0 0 41 41');
		expect(qr.querySelector('path')!.getAttribute('d')!.startsWith('M4 4h7v1h-7z')).toBe(true);
		expect(rows()[0]).toContain('tui active');
		expect(screen.getByLabelText<HTMLInputElement>('Name').value).toBe('');
		expect(screen.getByLabelText<HTMLInputElement>('Expires after (days)').value).toBe('90');
		await fireEvent.click(button('I have copied it'));
		expect(screen.queryByLabelText('Token for tui')).toBeNull();
		expect(screen.queryByRole('img', { name: 'QR code of the token for tui' })).toBeNull();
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

	it('says to copy by hand when the clipboard refuses', async () => {
		const writeText = vi.fn(async () => {
			throw new Error('denied');
		});
		Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
		await mount();
		await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'tui' } });
		await fireEvent.click(button('Mint token'));
		await settle();
		await fireEvent.click(button('Copy'));
		await settle();
		expect(writeText).toHaveBeenCalledWith(SECRET);
		expect(screen.getByRole('alert').textContent).toBe('Could not copy: select the token and copy it by hand.');
		expect(screen.queryByRole('status')).toBeNull();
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

	it('bounds the expiry by the maximum the API gives', async () => {
		const { api } = await mount(tokens({ maxExpiryDays: 30, defaultExpiryDays: 7 }));
		await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'tui' } });
		await fireEvent.input(screen.getByLabelText('Expires after (days)'), { target: { value: '31' } });
		await fireEvent.click(button('Mint token'));
		await settle();
		expect(api.mint).not.toHaveBeenCalled();
		const days = screen.getByLabelText('Expires after (days)');
		expect(document.getElementById(days.getAttribute('aria-describedby')!)!.textContent).toBe(
			'Give a whole number of days from 1 to 30.'
		);
		await fireEvent.input(days, { target: { value: '30' } });
		await fireEvent.click(button('Mint token'));
		await settle();
		expect(api.mint).toHaveBeenCalledWith('tui', 30);
	});

	it('shows Gordon\'s refusal of a mint', async () => {
		const { api } = await mount();
		vi.mocked(api.mint).mockRejectedValueOnce(new ApiError('a live token already has this name: revoke it, or pick another name', true));
		await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'laptop' } });
		await fireEvent.click(button('Mint token'));
		await settle();
		expect(screen.getByRole('alert').textContent).toBe(
			'Could not mint the token: a live token already has this name: revoke it, or pick another name'
		);
		expect(screen.queryByLabelText(/Token for/)).toBeNull();
		expect(api.load).toHaveBeenCalledTimes(1);
	});

	it('reads the list again after a mint that may have been stored, and says what to do', async () => {
		const { api } = await mount();
		vi.mocked(api.mint).mockRejectedValueOnce(new ApiError('Gordon did not answer in time'));
		await fireEvent.input(screen.getByLabelText('Name'), { target: { value: ' tui ' } });
		await fireEvent.click(button('Mint token'));
		await settle();
		expect(screen.getByRole('alert').textContent).toBe(
			'Could not mint the token: Gordon did not answer in time. It may have been minted all the same: if “tui” shows in the list, revoke it and mint again, since its token cannot be shown.'
		);
		expect(api.load).toHaveBeenCalledTimes(2);
		expect(screen.getByLabelText<HTMLInputElement>('Name').value).toBe(' tui ');
	});

	it('keeps the name and expiry read-only while a mint is sent', async () => {
		const { api } = await mount();
		let answer!: () => void;
		vi.mocked(api.mint).mockImplementationOnce(
			(name) => new Promise((resolve) => (answer = () => resolve({ secret: SECRET, token: token({ id: '3', name }) })))
		);
		await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'tui' } });
		await fireEvent.click(button('Mint token'));
		expect(screen.getByLabelText<HTMLInputElement>('Name').disabled).toBe(true);
		expect(screen.getByLabelText<HTMLInputElement>('Expires after (days)').disabled).toBe(true);
		answer();
		await settle();
		expect(screen.getByLabelText<HTMLInputElement>('Name').disabled).toBe(false);
		expect(screen.getByLabelText<HTMLInputElement>('Expires after (days)').disabled).toBe(false);
		expect(screen.getByLabelText<HTMLInputElement>('Token for tui').value).toBe(SECRET);
	});

	it('mints no other token while the one just minted is still shown', async () => {
		const { api } = await mount();
		await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'tui' } });
		await fireEvent.click(button('Mint token'));
		await settle();
		await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'phone' } });
		expect(button('Mint token').disabled).toBe(true);
		expect(screen.getByText('Copy the token above and dismiss it before minting another.')).toBeTruthy();
		await fireEvent.submit(screen.getByRole('form', { name: 'Mint a token' }));
		await settle();
		expect(api.mint).toHaveBeenCalledTimes(1);
		expect(screen.getByLabelText<HTMLInputElement>('Token for tui').value).toBe(SECRET);
		await fireEvent.click(button('I have copied it'));
		expect(button('Mint token').disabled).toBe(false);
		expect(screen.queryByText('Copy the token above and dismiss it before minting another.')).toBeNull();
		vi.mocked(api.mint).mockResolvedValueOnce({ secret: SECRET, token: token({ id: '4', name: 'phone' }) });
		await fireEvent.click(button('Mint token'));
		await settle();
		expect(api.mint).toHaveBeenLastCalledWith('phone', 90);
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
		expect(screen.getByRole('list', { name: 'Tokens' }).querySelectorAll('time')[2].getAttribute('title')).toBe('Dec 7, 2026, 12:30 UTC');
		expect(screen.queryByRole('button', { name: 'Revoke laptop' })).toBeNull();
		expect(screen.queryByRole('group', { name: 'Confirm' })).toBeNull();
	});

	it('keeps the choice to revoke while the revocation is sent', async () => {
		const { api } = await mount();
		let answer!: () => void;
		vi.mocked(api.revoke).mockImplementationOnce(
			(id) => new Promise((resolve) => (answer = () => resolve(token({ id, revokedAt: '2026-12-07T12:30:00Z' }))))
		);
		await fireEvent.click(button('Revoke laptop'));
		await fireEvent.click(button('Revoke'));
		expect(button('Keep it').disabled).toBe(true);
		expect(button('Revoke').disabled).toBe(true);
		answer();
		await settle();
		expect(rows()[0]).toContain('laptop revoked');
		expect(screen.queryByRole('group', { name: 'Confirm' })).toBeNull();
	});

	it('drops a read issued before a revocation, and reads again', async () => {
		const { api } = await mount();
		// An uncertain mint reads the list again; that read answers late.
		let stale!: () => void;
		vi.mocked(api.load).mockImplementationOnce(() => new Promise((resolve) => (stale = () => resolve(tokens()))));
		vi.mocked(api.mint).mockRejectedValueOnce(new ApiError('Gordon did not answer in time'));
		await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'tui' } });
		await fireEvent.click(button('Mint token'));
		await settle();
		expect(api.load).toHaveBeenCalledTimes(2);
		const revoked = token({ revokedAt: '2026-12-07T12:30:00Z' });
		vi.mocked(api.load).mockResolvedValueOnce(tokens({ tokens: [revoked] }));
		await fireEvent.click(button('Revoke laptop'));
		await fireEvent.click(button('Revoke'));
		await settle();
		expect(api.load).toHaveBeenCalledTimes(3);
		stale();
		await settle();
		expect(rows()).toEqual(['laptop revoked Created 2d ago · last used 1h ago · revoked 30m ago']);
	});

	it('drops a read issued before a mint, and reads again', async () => {
		const { api } = await mount();
		let stale!: () => void;
		vi.mocked(api.load).mockImplementationOnce(() => new Promise((resolve) => (stale = () => resolve(tokens()))));
		vi.mocked(api.mint).mockRejectedValueOnce(new ApiError('Gordon did not answer in time'));
		await fireEvent.input(screen.getByLabelText('Name'), { target: { value: 'tui' } });
		await fireEvent.click(button('Mint token'));
		await settle();
		const minted = token({ id: '3', name: 'tui', lastUsedAt: null });
		vi.mocked(api.load).mockResolvedValueOnce(tokens({ tokens: [minted, ...tokens().tokens] }));
		await fireEvent.click(button('Mint token'));
		await settle();
		expect(api.mint).toHaveBeenCalledTimes(2);
		expect(api.load).toHaveBeenCalledTimes(3);
		stale();
		await settle();
		expect(rows().map((r) => r.split(' Created')[0])).toEqual(['tui active', 'laptop active', 'old phone expired']);
	});

	it('shows a failed revocation and keeps the token active', async () => {
		const { api } = await mount();
		vi.mocked(api.revoke).mockRejectedValueOnce(new ApiError('database unavailable'));
		await fireEvent.click(button('Revoke laptop'));
		await fireEvent.click(button('Revoke'));
		await settle();
		expect(api.revoke).toHaveBeenCalledWith('1');
		expect(within(screen.getByRole('region', { name: 'API tokens' })).getAllByRole('alert').map((a) => a.textContent!.trim())).toContain(
			'Could not revoke laptop: database unavailable'
		);
		expect(rows()[0]).toContain('laptop active');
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
