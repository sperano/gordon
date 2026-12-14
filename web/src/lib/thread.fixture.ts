// A thread for the tests: every field set, overridable.
import type { RunStreamData } from '../run/lib/stored';
import type { Entry, RelatedTask, Thread } from './thread';

export const ATTEMPT = '7c9d0e1f-2a3b-4c5d-9e6f-7a8b9c0d1e2f.claude-code.0';

export function entry(id: number, over: Partial<Entry> = {}): Entry {
	return {
		id: String(id),
		at: '2026-12-06T12:00:00Z',
		source: 'vikunja',
		kind: 'owner_message',
		author: 'eric',
		detail: '',
		ref: '',
		body: `<p>message ${id}</p>`,
		...over
	};
}

export function related(id: string, title: string, status: RelatedTask['status'] = 'BACKLOG'): RelatedTask {
	return { id, vikunjaId: 1000 + Number(id), project: 'gordon', title, status };
}

export function stream(uid: string, over: Partial<RunStreamData> = {}): RunStreamData {
	return {
		taskUid: uid,
		runName: 'vik-1001-impl',
		run: JSON.stringify({ key: { cluster: 'c', namespace: 'n', taskUID: uid }, taskName: 'vik-1001-impl', phase: 'running' }),
		attempts: [
			JSON.stringify({
				id: ATTEMPT,
				key: { podUID: 'p', container: 'c', restart: 0 },
				podName: 'pod',
				runner: { kind: 'claude-code' },
				container: { state: 'running' },
				coverage: { state: 'following', lines: 2, gaps: 0, truncatedLines: 0 }
			})
		],
		events: 0,
		dropped: 0,
		sourceDropped: 0,
		ended: '',
		createdAt: '2026-12-06T12:01:00Z',
		updatedAt: '2026-12-06T12:01:00Z',
		...over
	};
}

/** A Lucarne message event of ATTEMPT, numbered n. */
export function runMessage(n: number, text: string) {
	return {
		seq: n,
		id: `${ATTEMPT}:e3b0:${n}:0`,
		attempt: ATTEMPT,
		kind: 'message',
		source: { line: n, part: 0 },
		message: { role: 'assistant', type: 'text', text }
	};
}

export function thread(over: Partial<Thread> = {}): Thread {
	return {
		task: {
			id: '1',
			vikunjaId: 1001,
			project: 'gordon',
			title: 'Add retry',
			status: 'RUNNING',
			mode: 'DO',
			agent: 'claude-opus',
			effort: 'high',
			cores: null,
			memory: null,
			local: false,
			manualSteps: false,
			fixSuggestions: false,
			archived: false,
			createdAt: '2026-12-06T11:00:00Z',
			updatedAt: '2026-12-06T12:00:00Z'
		},
		messageModes: ['ASK', 'DO', 'PLAN', 'NOTE'],
		agents: ['claude-opus', 'claude-sonnet', 'gpt-sol'],
		coreChoices: [],
		memoryChoices: [],
		labelChoices: { cores: null, memory: null, coresConflict: false, memoryConflict: false },
		moveProjects: ['dummy', 'sillage'],
		description: null,
		descriptionFormat: 'HTML',
		attachments: [],
		relations: { parents: [], subtasks: [], blockedBy: [], blocking: [], related: [] },
		siblings: [],
		pullRequests: [],
		builds: [],
		runs: [],
		runStreams: [],
		agentSubtasks: { proposals: [], wake: null },
		ownProposal: null,
		entries: [],
		truncated: false,
		...over
	};
}
