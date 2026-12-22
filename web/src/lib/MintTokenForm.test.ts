// The mint form on its own: what it hands its callbacks, the token it
// shows once, and the problems it refuses before sending. The card's tests
// (ApiTokensCard.test.ts) cover it inside the tokens section.
import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import { ApiError } from './api';
import { MAX_NAME_BYTES, type MintedToken } from './apitokens';
import { SECRET, token } from './apitokens.fixture';
import MintTokenForm from './MintTokenForm.svelte';

const DEFAULT_DAYS = 90;
const MAX_DAYS = 365;

const MINTED: MintedToken = { secret: SECRET, token: token({ id: '3', name: 'tui', lastUsedAt: null }) };

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

function mount(mint: (name: string, days: number) => Promise<MintedToken> = async () => MINTED) {
	const props = { defaultDays: DEFAULT_DAYS, maxDays: MAX_DAYS, mint: vi.fn(mint), onminted: vi.fn(), onuncertain: vi.fn() };
	render(MintTokenForm, props);
	return props;
}

const nameField = () => screen.getByLabelText<HTMLInputElement>('Name');
const daysField = () => screen.getByLabelText<HTMLInputElement>('Expires after (days)');
const button = (name: string) => screen.getByRole<HTMLButtonElement>('button', { name });

async function fill(name: string, days?: string) {
	await fireEvent.input(nameField(), { target: { value: name } });
	if (days !== undefined) {
		await fireEvent.input(daysField(), { target: { value: days } });
	}
}

async function submit() {
	await fireEvent.click(button('Mint token'));
	await settle();
}

function describedBy(field: HTMLInputElement): string {
	return document.getElementById(field.getAttribute('aria-describedby')!)!.textContent!;
}

describe('MintTokenForm', () => {
	it('starts with an empty name, the default expiry and its maximum, and no token', () => {
		mount();
		expect(nameField().value).toBe('');
		expect(daysField().value).toBe(String(DEFAULT_DAYS));
		expect(daysField().max).toBe(String(MAX_DAYS));
		expect(describedBy(daysField())).toBe(`At most ${MAX_DAYS}.`);
		expect(screen.queryByRole('group')).toBeNull();
		expect(document.body.textContent).not.toContain(SECRET);
	});

	it('hands the token minted to onminted once, and says nothing uncertain', async () => {
		const props = mount();
		await fill('tui', '30');
		await submit();
		expect(props.mint.mock.calls).toEqual([['tui', 30]]);
		expect(props.onminted.mock.calls).toEqual([[MINTED]]);
		expect(props.onuncertain).not.toHaveBeenCalled();
		expect(screen.getByLabelText<HTMLInputElement>('Token for tui').value).toBe(SECRET);
		expect(screen.queryByRole('alert')).toBeNull();
	});

	it('shows the token only until it is dismissed', async () => {
		mount();
		await fill('tui');
		await submit();
		expect(screen.getByRole('group', { name: /tui: copy this token now/ }).textContent).toContain(
			'It is shown only this once; Gordon keeps only its digest.'
		);
		await fireEvent.click(button('I have copied it'));
		expect(screen.queryByRole('group')).toBeNull();
		expect(document.body.textContent).not.toContain(SECRET);
		expect(document.querySelector('input[readonly]')).toBeNull();
	});

	it('sends one mint however often it is submitted while the first is under way', async () => {
		let answer!: (m: MintedToken) => void;
		const props = mount(() => new Promise((r) => (answer = r)));
		await fill('tui');
		await fireEvent.click(button('Mint token'));
		expect(button('Mint token').disabled).toBe(true);
		await fireEvent.submit(screen.getByRole('form', { name: 'Mint a token' }));
		await fireEvent.submit(screen.getByRole('form', { name: 'Mint a token' }));
		answer(MINTED);
		await settle();
		expect(props.mint).toHaveBeenCalledTimes(1);
		expect(props.onminted).toHaveBeenCalledTimes(1);
	});

	it('refuses a name longer than its byte limit, counted in UTF-8', async () => {
		const props = mount();
		// Two bytes each: within the limit in characters, past it in bytes.
		await fill('é'.repeat(MAX_NAME_BYTES / 2 + 1));
		await submit();
		expect(props.mint).not.toHaveBeenCalled();
		expect(nameField().getAttribute('aria-invalid')).toBe('true');
		expect(describedBy(nameField())).toBe(`Keep the name to ${MAX_NAME_BYTES} bytes.`);
		expect(daysField().getAttribute('aria-invalid')).toBeNull();
	});

	it('refuses an empty or fractional expiry beside its field, and keeps the name valid', async () => {
		const props = mount();
		for (const days of ['', '1.5', '0']) {
			await fill('tui', days);
			await submit();
			expect(daysField().getAttribute('aria-invalid')).toBe('true');
			expect(describedBy(daysField())).toBe(`Give a whole number of days from 1 to ${MAX_DAYS}.`);
			expect(nameField().getAttribute('aria-invalid')).toBeNull();
		}
		expect(props.mint).not.toHaveBeenCalled();
	});

	it('clears a field\'s problem once a submit finds it fixed', async () => {
		mount();
		await submit();
		expect(nameField().getAttribute('aria-invalid')).toBe('true');
		await fill('tui');
		await submit();
		expect(nameField().getAttribute('aria-invalid')).toBeNull();
		expect(screen.queryByRole('alert')).toBeNull();
	});

	it('says Gordon refused a mint, without reading the list again', async () => {
		const props = mount(async () => {
			throw new ApiError('a live token already has this name: revoke it, or pick another name', true);
		});
		await fill('laptop');
		await submit();
		expect(screen.getByRole('alert').textContent).toBe(
			'Could not mint the token: a live token already has this name: revoke it, or pick another name'
		);
		expect(props.onuncertain).not.toHaveBeenCalled();
		expect(props.onminted).not.toHaveBeenCalled();
		expect(nameField().value).toBe('laptop');
		expect(button('Mint token').disabled).toBe(false);
	});

	it('treats a failure that is not Gordon\'s refusal as maybe stored, and asks for the list', async () => {
		const props = mount(async () => {
			throw new TypeError('Failed to fetch');
		});
		await fill(' tui ');
		await submit();
		expect(screen.getByRole('alert').textContent).toBe(
			'Could not mint the token: Failed to fetch. It may have been minted all the same: if “tui” shows in the list, revoke it and mint again, since its token cannot be shown.'
		);
		expect(props.onuncertain).toHaveBeenCalledTimes(1);
		expect(props.onminted).not.toHaveBeenCalled();
		expect(screen.queryByRole('group')).toBeNull();
	});

	it('clears the last failure once a mint succeeds', async () => {
		const props = mount();
		props.mint.mockRejectedValueOnce(new ApiError('database unavailable'));
		await fill('tui');
		await submit();
		expect(screen.getByRole('alert').textContent).toContain('Could not mint the token: database unavailable.');
		await submit();
		expect(screen.queryByRole('alert')).toBeNull();
		expect(props.mint.mock.calls).toEqual([
			['tui', DEFAULT_DAYS],
			['tui', DEFAULT_DAYS]
		]);
	});

	it('forgets that the last token was copied when it shows the next', async () => {
		const writeText = vi.fn(async () => {});
		Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true });
		const props = mount();
		await fill('tui');
		await submit();
		await fireEvent.click(button('Copy'));
		await settle();
		expect(screen.getByRole('status').textContent).toBe('copied');
		await fireEvent.click(button('I have copied it'));
		props.mint.mockResolvedValueOnce({ secret: SECRET, token: token({ id: '4', name: 'phone' }) });
		await fill('phone');
		await submit();
		expect(screen.getByLabelText<HTMLInputElement>('Token for phone').value).toBe(SECRET);
		expect(screen.queryByRole('status')).toBeNull();
	});
});
