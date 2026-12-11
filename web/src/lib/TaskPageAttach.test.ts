import { act, fireEvent, render, screen, within } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import TaskPage from './TaskPage.svelte';
import type { Attachment, Thread, ThreadSide } from './thread';
import { thread } from './thread.fixture';
import { FakeSource } from './taskstream.fake';

const STORED: Attachment = {
	id: '9',
	vikunjaId: null,
	fileName: 'a.png',
	contentType: 'image/png',
	size: 3,
	createdAt: '2026-12-10T09:00:00Z',
	author: 'eric',
	url: '/api/attachments/9',
	missing: null
};

function sideOf(t: Thread, attachments: Attachment[]): ThreadSide {
	const { entries, truncated, ...side } = t;
	void entries;
	void truncated;
	return { ...side, attachments };
}

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

function mount(t: Thread) {
	const loadSide = vi.fn(async () => sideOf(t, [STORED]));
	const attach = {
		upload: vi.fn(async (file: File) => ({ id: '41', fileName: file.name, size: file.size })),
		attach: vi.fn(async () => [STORED])
	};
	render(TaskPage, {
		id: '1',
		load: async () => t,
		loadSide,
		loadEvents: async () => ({ events: [], next: null }),
		openSource: (url: string) => new FakeSource(url),
		defer: (r: () => void) => r(),
		attach
	});
	return { loadSide, attach };
}

describe('TaskPage attachments', () => {
	it('attaches a picked file to the task, then reads its attachments again', async () => {
		const { loadSide, attach } = mount(thread());
		await settle();
		const files = screen.getByRole('region', { name: 'Attachments' });
		await fireEvent.change(within(files).getByLabelText('Attach files'), {
			target: { files: [new File(['png'], 'a.png', { type: 'image/png' })] }
		});
		await settle();
		expect(attach.attach.mock.calls).toEqual([['1', ['41']]]);
		expect(loadSide).toHaveBeenCalledTimes(1);
		expect(within(files).getByRole('link', { name: 'a.png' }).getAttribute('href')).toBe('/api/attachments/9');
	});

	it('takes no file on an archived task', async () => {
		const t = thread();
		mount(thread({ task: { ...t.task, archived: true } }));
		await settle();
		expect(screen.queryByLabelText('Attach files')).toBeNull();
	});
});
