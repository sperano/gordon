import { render } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import StatusBadge from './StatusBadge.svelte';
import type { TaskStatus } from './thread';

const STATUSES: TaskStatus[] = ['BACKLOG', 'QUEUED', 'RUNNING', 'WAITING_ON_YOU', 'REVIEW', 'READY_TO_MERGE', 'DONE', 'WONT_DO'];

function paths(container: HTMLElement): string[] {
	return [...container.querySelectorAll('.status svg path')].map((p) => p.getAttribute('d') ?? '');
}

describe('StatusBadge', () => {
	it('leads the large badge with its status icon, hidden from assistive technology', () => {
		const { container } = render(StatusBadge, { status: 'DONE', large: true });
		const badge = container.querySelector('.status');
		expect(badge?.className).toContain('large');
		expect(badge?.className).toContain('done');
		expect(badge?.firstElementChild?.tagName.toLowerCase()).toBe('svg');
		expect(badge?.firstElementChild?.getAttribute('aria-hidden')).toBe('true');
		expect(badge?.firstElementChild?.getAttribute('viewBox')).toBe('0 0 24 24');
		expect(paths(container)).toEqual(['M4 12l5 5l11-11']);
		expect(badge?.textContent).toBe('done');
	});

	it('draws no icon on the normal and small badges', () => {
		for (const small of [false, true]) {
			const { container, unmount } = render(StatusBadge, { status: 'RUNNING', small });
			expect(container.querySelector('svg')).toBeNull();
			expect(container.querySelector('.status')?.className).not.toContain('large');
			expect(container.querySelector('.status')?.textContent).toBe('running');
			unmount();
		}
	});

	it('gives each status an icon of its own', () => {
		const icons = STATUSES.map((status) => {
			const { container, unmount } = render(StatusBadge, { status, large: true });
			const d = paths(container).join(' ');
			unmount();
			return d;
		});
		expect(icons.every((d) => d !== '')).toBe(true);
		expect(new Set(icons).size).toBe(STATUSES.length);
	});
});
