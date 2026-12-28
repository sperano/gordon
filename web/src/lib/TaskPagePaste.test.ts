// The thread page's images in messages: a screenshot pasted into the
// reply box is attached to the task and named in the message, and the
// thread shows the images its messages name among the task's attachments.
import { act, fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import type { CommandsApi } from './commands';
import TaskPage from './TaskPage.svelte';
import { FakeSource } from './taskstream.fake';
import type { Attachment, Thread } from './thread';
import { entry, thread } from './thread.fixture';
import { MAX_ATTACHMENTS } from './uploads';

const STORED: Attachment = {
	id: '9',
	uploadId: '41',
	fileName: 'shot.png',
	contentType: 'image/png',
	size: 3,
	createdAt: '2026-12-10T09:00:00Z',
	author: 'eric',
	url: '/api/attachments/9',
	missing: null
};

const HINT = 'Paste a screenshot to attach it and show it in the message.';

function setup(t: Thread) {
	const commands: CommandsApi = {
		sendMessage: vi.fn(async () => ({ task: '1', command: 'note', duplicate: false })),
		retract: vi.fn(),
		command: vi.fn(),
		setAgent: vi.fn(),
		setResources: vi.fn(),
		setAccount: vi.fn(),
		moveTask: vi.fn(),
		setMode: vi.fn(),
		approvePlan: vi.fn(),
		keepPlan: vi.fn(),
		planNow: vi.fn(),
		cancelPlanning: vi.fn(),
		outcome: vi.fn(async () => ({ state: 'waiting' as const }))
	};
	const attach = {
		upload: vi.fn(async (file: File) => ({ id: '41', fileName: file.name, size: file.size })),
		attach: vi.fn(async () => [STORED])
	};
	const { entries, truncated, ...side } = t;
	void entries;
	void truncated;
	const loadSide = vi.fn(async () => ({ ...side, attachments: [STORED] }));
	render(TaskPage, {
		id: t.task.id,
		load: async () => t,
		loadSide,
		loadEvents: async () => ({ events: [], next: null }),
		openSource: (url: string) => new FakeSource(url),
		defer: (r: () => void) => r(),
		commands,
		attach,
		newKey: () => 'k1'
	});
	return { commands, attach, loadSide };
}

async function settle() {
	await act(() => new Promise((r) => setTimeout(r, 0)));
}

const thread_ = () => screen.getByRole('list', { name: 'Thread' });

describe('TaskPage images in messages', () => {
	it('shows the attached images a message names, and keeps any other image reference as text', async () => {
		const note = entry(5, {
			source: 'gordon',
			detail: 'note',
			body: 'Seen ![shot.png](/api/attachments/9) and ![gone](/api/attachments/77)'
		});
		setup(thread({ attachments: [STORED], entries: [note] }));
		await settle();
		const images = [...thread_().querySelectorAll('img:not([alt=""])')].map((i) => [i.getAttribute('src'), i.getAttribute('alt')]);
		expect(images).toEqual([['/api/attachments/9', 'shot.png']]);
		expect(thread_().textContent).toContain('![gone](/api/attachments/77)');
	});

	it('attaches a screenshot pasted into the reply box to the task, and sends the note naming it', async () => {
		const { commands, attach, loadSide } = setup(thread());
		await settle();
		expect(screen.getByText(HINT)).toBeTruthy();
		await fireEvent.click(screen.getByRole('radio', { name: 'note' }));
		const box = screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Message' });
		box.setSelectionRange(0, 0);
		await fireEvent.paste(box, { clipboardData: { files: [new File(['png'], 'shot.png', { type: 'image/png' })] } });
		await settle();
		expect(attach.attach.mock.calls).toEqual([['1', ['41']]]);
		expect(loadSide).toHaveBeenCalledTimes(1);
		expect(box.value).toBe('![shot.png](/api/attachments/9)\n\n');
		await fireEvent.click(screen.getByRole('button', { name: 'Send' }));
		await settle();
		expect(commands.sendMessage).toHaveBeenCalledWith('1', 'k1', 'NOTE', '![shot.png](/api/attachments/9)\n\n');
	});

	it("refuses a file pasted into the reply box once the task holds the most attachments", async () => {
		const held = Array.from({ length: MAX_ATTACHMENTS }, (_, i) => ({ ...STORED, id: `${i + 1}` }));
		const { attach } = setup(thread({ attachments: held }));
		await settle();
		const box = screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Message' });
		await fireEvent.paste(box, { clipboardData: { files: [new File(['png'], 'shot.png', { type: 'image/png' })] } });
		await settle();
		expect(screen.getByRole('alert').textContent).toBe(`shot.png: a task takes at most ${MAX_ATTACHMENTS} attachments`);
		expect(attach.upload).not.toHaveBeenCalled();
		expect(box.value).toBe('');
	});

	it('takes no pasted file on an archived task', async () => {
		const t = thread();
		setup(thread({ task: { ...t.task, archived: true } }));
		await settle();
		expect(screen.getByRole('textbox', { name: 'Message' })).toBeTruthy();
		expect(screen.queryByText(HINT)).toBeNull();
	});

	it("takes no pasted file in a chat's reply box", async () => {
		const t = thread({ messageModes: ['ASK'] });
		setup({ ...t, task: { ...t.task, id: '1000009', kind: 'PROJECT_CHAT', project: 'sillage', title: 'sillage chat' } });
		await settle();
		expect(screen.getByRole('textbox', { name: 'Message' })).toBeTruthy();
		expect(screen.queryByText(HINT)).toBeNull();
	});
});
