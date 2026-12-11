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

	it('draws each status with its own icon', () => {
		const expected: Record<TaskStatus, string[]> = {
			BACKLOG: ['M3 13h5l2 3h4l2-3h5', 'M5 5h14l2 8v6H3v-6z'],
			QUEUED: ['M12 3a9 9 0 1 0 0 18a9 9 0 1 0 0-18z', 'M12 7v5l3 2'],
			RUNNING: ['M7 4l13 8l-13 8z'],
			WAITING_ON_YOU: ['M12 4a4 4 0 1 0 0 8a4 4 0 1 0 0-8z', 'M4 21c0-4 4-6 8-6s8 2 8 6'],
			REVIEW: ['M2 12s4-7 10-7s10 7 10 7s-4 7-10 7S2 12 2 12z', 'M12 9a3 3 0 1 0 0 6a3 3 0 1 0 0-6z'],
			READY_TO_MERGE: ['M6 3v18', 'M6 9c0 5 12 4 12 12', 'M18 3a2 2 0 1 0 0 4a2 2 0 1 0 0-4z'],
			DONE: ['M4 12l5 5l11-11'],
			WONT_DO: ['M12 3a9 9 0 1 0 0 18a9 9 0 1 0 0-18z', 'M5.6 5.6l12.8 12.8']
		};
		for (const status of STATUSES) {
			const { container, unmount } = render(StatusBadge, { status, large: true });
			expect(paths(container), status).toEqual(expected[status]);
			unmount();
		}
		const icons = STATUSES.map((status) => expected[status].join(' '));
		expect(new Set(icons).size).toBe(STATUSES.length);
	});
});
