import { fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import RunBlock from './RunBlock.svelte';
import { stream } from './thread.fixture';
import { StoredRun, decodeHeader } from '../run/lib/stored';

const UID = 'uid-1';
const FOOT_LIVE = 'Streaming from the pod as Gordon stores it.';
const FOOT_ENDED = 'As Gordon stored it from the pod.';

function view(ended: string) {
	return new StoredRun(decodeHeader(stream(UID, { ended }))).view();
}

function button() {
	return screen.getByRole('button', { name: /Collapse|Expand/ });
}

describe('RunBlock', () => {
	it('collapses a live run once it ends', async () => {
		const onopen = vi.fn();
		const r = render(RunBlock, { view: view(''), onopen });
		expect(screen.getByText(FOOT_LIVE)).toBeTruthy();
		await r.rerender({ view: view('run_finished'), onopen });
		expect(screen.queryByText(FOOT_ENDED)).toBeNull();
		expect(button().textContent?.trim()).toBe('Expand');
		expect(button().getAttribute('aria-expanded')).toBe('false');
		expect(onopen).not.toHaveBeenCalled();
	});

	it('collapses on end even after the reader toggled it while live', async () => {
		const onopen = vi.fn();
		const r = render(RunBlock, { view: view(''), onopen });
		await fireEvent.click(button());
		expect(button().textContent?.trim()).toBe('Expand');
		await fireEvent.click(button());
		expect(screen.getByText(FOOT_LIVE)).toBeTruthy();
		await r.rerender({ view: view('run_finished'), onopen });
		expect(button().textContent?.trim()).toBe('Expand');
		expect(onopen).not.toHaveBeenCalled();
	});

	it('opens an ended run on Expand and reads its missing events once', async () => {
		const onopen = vi.fn();
		const r = render(RunBlock, { view: view(''), onopen });
		await r.rerender({ view: view('run_finished'), onopen });
		await fireEvent.click(button());
		expect(screen.getByText(FOOT_ENDED)).toBeTruthy();
		expect(button().textContent?.trim()).toBe('Collapse');
		expect(onopen).toHaveBeenCalledTimes(1);
		expect(onopen).toHaveBeenCalledWith(UID);
	});

	it('starts collapsed for a run that had ended and reads nothing', () => {
		const onopen = vi.fn();
		render(RunBlock, { view: view('run_finished'), onopen });
		expect(button().textContent?.trim()).toBe('Expand');
		expect(screen.queryByText(FOOT_ENDED)).toBeNull();
		expect(onopen).not.toHaveBeenCalled();
	});
});
