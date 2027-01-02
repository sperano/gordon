import { fireEvent, render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import ThreadEntry from './ThreadEntry.svelte';
import { entry } from './thread.fixture';

/** Two hours and a half after the fixture's entries. */
const NOW = Date.parse('2026-12-06T14:30:00Z');

describe('ThreadEntry', () => {
	it('shows a message with its author, kind, detail and source link', () => {
		const { container } = render(ThreadEntry, { now: NOW,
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
		expect(container.querySelector('.avatar img')).toBeNull();
		expect([...container.querySelectorAll('header .chip')].map((c) => c.textContent)).toEqual(['review', 'blocking']);
		const time = container.querySelector('time');
		expect(time?.textContent).toBe('2h ago');
		expect(time?.getAttribute('title')).toBe('Dec 6, 2026, 12:00 UTC');
		expect(screen.getByRole('link', { name: 'source' }).getAttribute('href')).toBe(
			'https://github.com/sperano/gordon/pull/72#pullrequestreview-1'
		);
		expect(container.querySelector('.body em')?.textContent).toBe('finding');
	});

	it("shows an agent's reply with no kind chip, only its detail", () => {
		const { container } = render(ThreadEntry, { now: NOW,
			entry: entry(1, { source: 'gordon', kind: 'agent_reply', author: 'claude-opus', detail: 'ask', body: 'Because.' })
		});
		expect([...container.querySelectorAll('header .chip')].map((c) => c.textContent)).toEqual(['chat']);
		expect(container.querySelector('article')?.classList.contains('streaming')).toBe(false);
		expect(container.querySelector('article')?.getAttribute('aria-busy')).toBe('false');
	});

	it('shows a reply still streaming quietly: no chip, not even its progress, and busy', () => {
		const { container } = render(ThreadEntry, { now: NOW, streaming: true,
			progress: { label: 'chat · answering…', tone: 'info' },
			entry: entry(1, { source: 'gordon', kind: 'agent_reply', author: 'claude-opus', detail: 'ask', body: 'Checking' })
		});
		expect(container.querySelectorAll('header .chip')).toHaveLength(0);
		expect(screen.queryByRole('status')).toBeNull();
		const article = container.querySelector('article');
		expect(article?.classList.contains('streaming')).toBe(true);
		expect(article?.getAttribute('aria-busy')).toBe('true');
		expect(container.querySelector('.body')?.textContent).toContain('Checking');
	});

	it("renders a Vikunja comment written as Markdown, and one in HTML as HTML", () => {
		const md = render(ThreadEntry, { now: NOW,
			entry: entry(1, { source: 'vikunja', kind: 'agent_reply', body: '**Done**\n\n- one\n- two' })
		});
		expect(md.container.querySelector('.body strong')?.textContent).toBe('Done');
		expect([...md.container.querySelectorAll('.body li')].map((li) => li.textContent)).toEqual(['one', 'two']);
		md.unmount();
		const html = render(ThreadEntry, { now: NOW,
			entry: entry(1, { source: 'vikunja', kind: 'comment', body: '<p>**kept**</p>' })
		});
		expect(html.container.querySelector('.body p')?.textContent).toBe('**kept**');
		expect(html.container.querySelector('.body strong')).toBeNull();
	});

	it("shows Vikunja's avatar and falls back to the account initial if it cannot load", async () => {
		const { container } = render(ThreadEntry, { now: NOW, entry: entry(1, { author: 'claude-opus' }) });
		const image = container.querySelector<HTMLImageElement>('.avatar img');
		expect(image?.src).toBe('https://assets.spe.quebec/avatars/claude-opus.png?v=e28970021518');
		expect(container.querySelector('.avatar')?.textContent?.trim()).toBe('');

		await fireEvent.error(image!);
		expect(container.querySelector('.avatar img')).toBeNull();
		expect(container.querySelector('.avatar')?.textContent?.trim()).toBe('C');
	});

	it("names a Gordon review's check rather than the bot that posted it", () => {
		for (const kind of ['review_verdict', 'agent_reply']) {
			const { container, unmount } = render(ThreadEntry, { now: NOW,
				entry: entry(1, { source: 'github', kind, author: 'gordon-cole-ai[bot]', reviewer: 'review/pr-challenger', body: 'x' })
			});
			expect(container.querySelector('header strong')?.textContent).toBe('review/pr-challenger');
			expect(container.querySelector('.avatar')?.textContent).toBe('R');
			unmount();
		}
		const { container } = render(ThreadEntry, { now: NOW,
			entry: entry(1, { source: 'github', kind: 'review_verdict', author: 'cubic-dev-ai[bot]', reviewer: null, body: 'x' })
		});
		expect(container.querySelector('header strong')?.textContent).toBe('cubic-dev-ai[bot]');
	});

	it("names the source when a message has no author, and the owner's message has no kind chip", () => {
		const { container } = render(ThreadEntry, { now: NOW, entry: entry(1, { author: '', ref: 'vik-1' }) });
		expect(container.querySelector('header strong')?.textContent).toBe('vikunja');
		expect(container.querySelectorAll('header .chip')).toHaveLength(0);
		expect(screen.queryByRole('link')).toBeNull();
	});

	it.each([
		['ask', 'chat'],
		['do', 'do']
	])('shows a message\'s stored %s detail as %s', (detail, want) => {
		const { container } = render(ThreadEntry, { now: NOW, entry: entry(1, { kind: 'agent_reply', detail }) });
		expect(container.querySelector('header .chip.info')?.textContent).toBe(want);
	});

	it.each([
		['ask', 'chat'],
		['do', 'do']
	])('shows an event\'s stored %s detail as %s', (detail, want) => {
		const { container } = render(ThreadEntry, { now: NOW,
			entry: entry(1, { source: 'gordon', kind: 'step', author: '', detail, ref: '', body: '' })
		});
		expect(container.querySelector('.event .what')?.textContent?.replace(/\s+/g, ' ').trim()).toBe(`step ${want}`);
	});

	it("shows an event as a line, Gordon's body as text behind Details", () => {
		const { container } = render(ThreadEntry, { now: NOW,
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
		const time = container.querySelector('.event time');
		expect(time?.textContent).toBe('2h ago');
		expect(time?.getAttribute('title')).toBe('Dec 6, 2026, 12:00 UTC');
		expect(container.querySelector('details summary')?.textContent).toBe('Details');
		expect(container.querySelector('details pre')?.textContent).toBe('$ just dns\nexit 1');
	});

	it("renders a message sent through Gordon as Markdown, with how far it got in place of its detail", () => {
		const { container } = render(ThreadEntry, { now: NOW,
			entry: entry(1, { source: 'gordon', kind: 'owner_message', detail: 'do', ref: 'message/42', body: 'wrap the *call*' }),
			progress: { label: 'do → run started', tone: 'running' }
		});
		expect(container.querySelector('.body em')?.textContent).toBe('call');
		const chips = [...container.querySelectorAll('header .chip')];
		expect(chips.map((c) => c.textContent)).toEqual(['do → run started']);
		expect(chips[0].classList.contains('running')).toBe(true);
		expect(screen.queryByRole('button')).toBeNull();
	});

	it("gives a held ask's chip the hold notice as its tooltip", () => {
		const title = 'The ask is held: Session ask-gordon is resuming after its idle suspension.';
		render(ThreadEntry, { now: NOW,
			entry: entry(1, { source: 'gordon', kind: 'owner_message', detail: 'ask', body: 'why?' }),
			progress: { label: 'chat · answering… · relaunching session…', tone: 'info', title }
		});
		expect(screen.getByRole('status').getAttribute('title')).toBe(title);
		expect(screen.getByRole('status').textContent).toBe('chat · answering… · relaunching session…');
	});

	it('offers to retract a queued message, naming it', async () => {
		const onretract = vi.fn();
		render(ThreadEntry, { now: NOW,
			entry: entry(1, { source: 'gordon', kind: 'owner_message', detail: 'do', ref: 'message/42', body: 'go' }),
			progress: { label: 'do · queued', tone: 'info', retract: '42' },
			onretract
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Retract' }));
		expect(onretract.mock.calls).toEqual([['42']]);
	});

	it('shows no retract on a page that sends nothing', () => {
		render(ThreadEntry, { now: NOW,
			entry: entry(1, { source: 'gordon', kind: 'owner_message', detail: 'do', ref: 'message/42', body: 'go' }),
			progress: { label: 'do · queued', tone: 'info', retract: '42' }
		});
		expect(screen.queryByRole('button', { name: 'Retract' })).toBeNull();
	});

	it("shows a refused command's notice as its sentence, its escaped Markdown literal", () => {
		const { container } = render(ThreadEntry, { now: NOW,
			entry: entry(1, { source: 'gordon', kind: 'notice', author: 'gordon', detail: 'refused task-done', body: 'do was refused: \\*task-done\\*' })
		});
		expect(container.querySelector('.body')?.textContent?.trim()).toBe('do was refused: *task-done*');
		expect(container.querySelector('.body em')).toBeNull();
	});

	it("renders a Markdown notice, its marker hidden", () => {
		const { container } = render(ThreadEntry, { now: NOW,
			entry: entry(1, { source: 'gordon', kind: 'notice', author: 'gordon', detail: 'merge-steps',
				body: 'MERGED [o/r\\#1](https://github.com/o/r/pull/1). RUN `just dns`.\n\n<!-- gordon:merge-steps entry=5 -->' })
		});
		const link = container.querySelector('.body a');
		expect(link?.getAttribute('href')).toBe('https://github.com/o/r/pull/1');
		expect(link?.textContent).toBe('o/r#1');
		expect(container.querySelector('.body code')?.textContent).toBe('just dns');
		expect(container.querySelector('.body')?.textContent).not.toContain('gordon:merge-steps');
	});

	it('renders a notice recorded in HTML as HTML', () => {
		const { container } = render(ThreadEntry, { now: NOW,
			entry: entry(1, { source: 'gordon', kind: 'notice', author: 'gordon', detail: 'stop',
				body: '<p>THE CARD MOVED TO <code>To-Do</code>.</p>' })
		});
		expect(container.querySelector('.body code')?.textContent).toBe('To-Do');
		expect(container.querySelector('.body')?.textContent?.trim()).toBe('THE CARD MOVED TO To-Do.');
	});

	it("renders a notice Gordon recorded as its HTML, made safe", () => {
		const { container } = render(ThreadEntry, { now: NOW,
			entry: entry(1, { source: 'gordon', kind: 'notice', author: 'gordon', detail: 'merged',
				body: '<p>MERGED <a href="https://github.com/o/r/pull/1">o/r#1</a>.</p><script>x</script>' })
		});
		const link = container.querySelector('.body p a');
		expect(link?.getAttribute('href')).toBe('https://github.com/o/r/pull/1');
		expect(link?.textContent).toBe('o/r#1');
		expect(container.querySelector('.body script')).toBeNull();
	});

	it('links an event whose ref is a link, and names an unknown kind as it is', () => {
		const { container } = render(ThreadEntry, { now: NOW,
			entry: entry(1, { source: 'github', kind: 'merge_train', author: 'gordon', detail: 'moved', ref: 'https://example.com/x', body: '' })
		});
		expect(container.querySelector('.event .chip')?.textContent).toBe('merge_train');
		expect(screen.getByRole('link', { name: 'https://example.com/x' })).toBeTruthy();
		expect(container.querySelector('details')).toBeNull();
	});

	it("shows a run event without its Kelos run name", () => {
		const { container } = render(ThreadEntry, { now: NOW,
			entry: entry(1, { source: 'gordon', kind: 'run_event', author: 'claude-opus', detail: 'started', ref: 'vik-1-x-impl-opus', body: '' })
		});
		expect(container.querySelector('.event .what')?.textContent?.replace(/\s+/g, ' ').trim()).toBe('run claude-opus started');
		expect(container.textContent).not.toContain('vik-1-x-impl-opus');
		expect(container.querySelector('.event code')).toBeNull();
	});

	it('still links a pull request event by its ref', () => {
		const { container } = render(ThreadEntry, { now: NOW,
			entry: entry(1, { source: 'github', kind: 'pr_event', author: 'claude-opus', detail: 'opened', ref: 'https://github.com/o/r/pull/7', body: '' })
		});
		expect(screen.getByRole('link', { name: 'https://github.com/o/r/pull/7' }).getAttribute('href')).toBe('https://github.com/o/r/pull/7');
		expect(container.querySelector('.event .what')?.textContent?.replace(/\s+/g, ' ').trim()).toBe('pull request claude-opus opened https://github.com/o/r/pull/7');
	});

	it('offers the branch on a message only when the page can create one, and lists its branches', async () => {
		const onbranch = vi.fn();
		const { container, rerender } = render(ThreadEntry, { now: NOW, entry: entry(1) });
		expect(screen.queryByRole('button', { name: 'Branch into subtask' })).toBeNull();
		await rerender({
			entry: entry(1),
			onbranch,
			branches: [
				{ state: 'created', key: 'a', title: 'Cover the cap', task: '77' },
				{ state: 'creating', key: 'b', title: 'Second' },
				{ state: 'refused', key: 'c', title: 'Third', why: 'refused: unknown-agent' }
			]
		});
		const button = screen.getByRole('button', { name: 'Branch into subtask' });
		expect(button.classList.contains('reveal')).toBe(true);
		await fireEvent.click(button);
		expect(onbranch).toHaveBeenCalledTimes(1);
		expect(screen.getByRole('link', { name: 'Cover the cap' }).getAttribute('href')).toBe('/tasks/77');
		expect([...container.querySelectorAll('.branches .chip')].map((c) => c.textContent)).toEqual([
			'branched',
			'branching · Gordon is creating the subtask',
			'branch refused: unknown-agent'
		]);
	});

	it("gives the global chat's branch into a new task the reveal class too, and lists its branches", () => {
		const { container } = render(ThreadEntry, { now: NOW,
			entry: entry(1),
			onbranch: vi.fn(),
			branchNew: true,
			branches: [{ state: 'created', key: 'a', title: 'Cover the cap', task: '77' }]
		});
		const button = screen.getByRole('button', { name: 'Branch into a new task' });
		expect(button.classList.contains('reveal')).toBe(true);
		expect(button.getAttribute('title')).toBe('Create a task from this message');
		expect([...container.querySelectorAll('.branches .chip')].map((c) => c.textContent)).toEqual(['branched']);
	});

	it('links the subtask an event names, and has no branch button on an event', () => {
		render(ThreadEntry, { now: NOW,
			entry: entry(2, { source: 'gordon', kind: 'subtask_event', author: '', detail: 'branched', ref: 'task/77', body: 'Cover the cap' }),
			onbranch: vi.fn()
		});
		expect(screen.getByRole('link', { name: 'Cover the cap' }).getAttribute('href')).toBe('/tasks/77');
		expect(screen.queryByRole('button', { name: 'Branch into subtask' })).toBeNull();
		expect(screen.queryByText('Details')).toBeNull();
	});
});
