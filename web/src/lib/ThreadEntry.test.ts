import { render, screen } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import ThreadEntry from './ThreadEntry.svelte';
import { entry } from './thread.fixture';

describe('ThreadEntry', () => {
	it('shows a message with its author, kind, detail and source link', () => {
		const { container } = render(ThreadEntry, {
			entry: entry(1, {
				source: 'github',
				kind: 'review_verdict',
				author: 'pr-challenger',
				detail: 'blocking',
				ref: 'https://github.com/sperano/gordon/pull/72#pullrequestreview-1',
				body: 'One *finding*'
			})
		});
		expect(container.querySelector('.avatar')?.textContent).toBe('P');
		expect([...container.querySelectorAll('header .chip')].map((c) => c.textContent)).toEqual(['review', 'blocking']);
		expect(container.querySelector('time')?.textContent).toBe('2026-12-06 12:00:00 UTC');
		expect(screen.getByRole('link', { name: 'source' }).getAttribute('href')).toBe(
			'https://github.com/sperano/gordon/pull/72#pullrequestreview-1'
		);
		expect(container.querySelector('.body em')?.textContent).toBe('finding');
	});

	it("names the source when a message has no author, and the owner's message has no kind chip", () => {
		const { container } = render(ThreadEntry, { entry: entry(1, { author: '', ref: 'vik-1' }) });
		expect(container.querySelector('header strong')?.textContent).toBe('vikunja');
		expect(container.querySelectorAll('header .chip')).toHaveLength(0);
		expect(screen.queryByRole('link')).toBeNull();
	});

	it("shows an event as a line, Gordon's body as text behind Details", () => {
		const { container } = render(ThreadEntry, {
			entry: entry(1, {
				source: 'gordon',
				kind: 'step',
				author: '',
				detail: 'failed',
				ref: 'just dns',
				body: '$ just dns\nexit 1'
			})
		});
		expect(container.querySelector('.event .what')?.textContent?.replace(/\s+/g, ' ').trim()).toBe('step failed just dns');
		expect(container.querySelector('details summary')?.textContent).toBe('Details');
		expect(container.querySelector('details pre')?.textContent).toBe('$ just dns\nexit 1');
	});

	it('links an event whose ref is a link, and names an unknown kind as it is', () => {
		const { container } = render(ThreadEntry, {
			entry: entry(1, { source: 'github', kind: 'merge_train', author: 'gordon', detail: 'moved', ref: 'https://example.com/x', body: '' })
		});
		expect(container.querySelector('.event .chip')?.textContent).toBe('merge_train');
		expect(screen.getByRole('link', { name: 'https://example.com/x' })).toBeTruthy();
		expect(container.querySelector('details')).toBeNull();
	});
});
