import { describe, expect, it } from 'vitest';
import type { Fetch } from './api';
import {
	checksOf,
	configsOf,
	draftProblems,
	emptyDraft,
	inputOf,
	loadOptions,
	MAX_AGENT_CONFIGS,
	MAX_CI_CHECKS,
	onboardedMessage,
	onboardProject,
	refusedField,
	toggleConfig,
	withExisting
} from './newproject';
import { draft, OPTIONS } from './newproject.fixture';

function answering(data: unknown) {
	const bodies: { query: string; variables: Record<string, unknown> }[] = [];
	const fetchFn: Fetch = async (_input, init) => {
		bodies.push(JSON.parse(init.body as string));
		return new Response(JSON.stringify({ data }), { status: 200 });
	};
	return { bodies, fetchFn };
}

describe('new project data', () => {
	it('reads what the form offers', async () => {
		expect(await loadOptions(answering({ newProjectOptions: OPTIONS }).fetchFn)).toEqual(OPTIONS);
	});

	it('sends the answers under the key, started or not', async () => {
		const receipt = { project: 'hollingsworth', command: 'create-task', duplicate: false };
		const { bodies, fetchFn } = answering({ onboardProject: receipt });
		expect(await onboardProject(fetchFn, draft(), 'k1', false)).toEqual(receipt);
		expect(bodies[0].variables).toEqual({
			key: 'k1',
			start: false,
			project: { name: 'courge', existing: false, visibility: 'private', license: 'none', description: '', agentConfigs: [], ciChecks: [] }
		});
	});

	it('starts with nothing picked: a new repository has no default visibility or license', () => {
		expect(emptyDraft()).toMatchObject({ existing: false, visibility: '', license: '', detectConfigs: false, detectChecks: false });
	});

	it('sends a new repository\'s own answers, trimmed, and its lists as written', () => {
		const d = draft({
			name: ' courge ',
			visibility: 'public',
			license: 'mit',
			description: ' A squash ',
			title: ' Courge ',
			parent: 'gordon',
			agentConfigs: ['web', 'go-service'],
			otherConfigs: 'haskell, zig web',
			ciChecks: ' test \n\nbuild (linux)\n'
		});
		expect(inputOf(d)).toEqual({
			name: 'courge',
			existing: false,
			visibility: 'public',
			license: 'mit',
			description: 'A squash',
			title: 'Courge',
			parent: 'gordon',
			agentConfigs: ['web', 'go-service', 'haskell', 'zig'],
			ciChecks: ['test', 'build (linux)']
		});
	});

	it('gives an existing repository no visibility, license or description, and leaves its lists to the script', () => {
		const d = withExisting(draft({ description: 'ignored', agentConfigs: ['web'], ciChecks: 'test' }), true);
		expect(inputOf(d)).toEqual({ name: 'courge', existing: true, agentConfigs: null, ciChecks: null });
		expect(inputOf({ ...d, detectConfigs: false, detectChecks: false })).toEqual({
			name: 'courge',
			existing: true,
			agentConfigs: ['web'],
			ciChecks: ['test']
		});
	});

	it('detects nothing for a new repository, whatever was ticked before', () => {
		const d = withExisting(withExisting(draft(), true), false);
		expect(d).toMatchObject({ existing: false, detectConfigs: false, detectChecks: false });
		expect(inputOf({ ...draft(), detectConfigs: true, detectChecks: true })).toMatchObject({ agentConfigs: [], ciChecks: [] });
	});

	it('keeps the AgentConfigs in the order they were picked', () => {
		let d = toggleConfig(toggleConfig(draft(), 'web'), 'go-service');
		expect(configsOf(d)).toEqual(['web', 'go-service']);
		d = toggleConfig(d, 'web');
		expect(configsOf(d)).toEqual(['go-service']);
		expect(checksOf(draft({ ciChecks: '\n a \n' }))).toEqual(['a']);
	});

	it('finds nothing wrong with a filled draft', () => {
		expect(draftProblems(draft(), OPTIONS)).toEqual({});
		expect(draftProblems(withExisting(draft({ visibility: '', license: '' }), true), OPTIONS)).toEqual({});
	});

	it.each(['', 'Courge', 'cou rge', '-courge', 'courge-', 'sperano/courge', 'a'.repeat(64)])('refuses the name %j', (name) => {
		expect(draftProblems(draft({ name }), OPTIONS).name).toMatch(/^Give a name of 1 to 63 characters/);
	});

	it('refuses a name that is a project already', () => {
		expect(draftProblems(draft({ name: 'gordon' }), OPTIONS).name).toBe('gordon is already a project.');
	});

	it('asks a new repository for its visibility and license', () => {
		expect(draftProblems(draft({ visibility: '', license: '' }), OPTIONS)).toEqual({
			visibility: 'Pick a visibility: a new repository has no default.',
			license: 'Pick a license: a new repository has no default.'
		});
	});

	it('bounds the description, the title and the lists', () => {
		const many = (n: number) => Array.from({ length: n }, (_, i) => `c${i}`);
		expect(draftProblems(draft({ description: 'é'.repeat(351) }), OPTIONS).description).toBe('Keep the description to 350 characters.');
		expect(draftProblems(draft({ description: 'é'.repeat(350) }), OPTIONS)).toEqual({});
		expect(draftProblems(draft({ title: 'x'.repeat(101) }), OPTIONS).title).toBe('Keep the title to 100 characters.');
		// Counted in code points: an emoji is one character, two UTF-16 units.
		expect(draftProblems(draft({ description: '😀'.repeat(350) }), OPTIONS)).toEqual({});
		expect(draftProblems(draft({ description: '😀'.repeat(351) }), OPTIONS).description).toBe('Keep the description to 350 characters.');
		expect(draftProblems(draft({ title: '😀'.repeat(100) }), OPTIONS)).toEqual({});
		expect(draftProblems(draft({ title: '😀'.repeat(101) }), OPTIONS).title).toBe('Keep the title to 100 characters.');
		expect(draftProblems(draft({ parent: 'courge' }), OPTIONS).parent).toBe('A project is not its own parent.');
		expect(draftProblems(draft({ otherConfigs: 'Go_Service ok bad!' }), OPTIONS).agentConfigs).toBe(
			'Go_Service, bad! are not AgentConfig names (a-z, 0-9 and -).'
		);
		expect(draftProblems(draft({ otherConfigs: 'Bad' }), OPTIONS).agentConfigs).toBe('Bad is not an AgentConfig name (a-z, 0-9 and -).');
		expect(draftProblems(draft({ otherConfigs: many(MAX_AGENT_CONFIGS + 1).join(' ') }), OPTIONS).agentConfigs).toBe('Name at most 16 AgentConfigs.');
		expect(draftProblems(draft({ ciChecks: many(MAX_CI_CHECKS + 1).join('\n') }), OPTIONS).ciChecks).toBe('Name at most 32 checks.');
		expect(draftProblems(draft({ ciChecks: 'x'.repeat(101) }), OPTIONS).ciChecks).toBe("Keep each check's name to 100 characters.");
		expect(draftProblems(draft({ ciChecks: 'test\ntest' }), OPTIONS).ciChecks).toBe('A check is named twice.');
	});

	it('leaves lists the script decides unchecked', () => {
		const d = withExisting(draft({ otherConfigs: 'Bad', ciChecks: 'a\na' }), true);
		expect(draftProblems(d, OPTIONS)).toEqual({});
	});

	it.each([
		['invalid new project: name "sillage" is already onboarded (project sillage, repository sperano/sillage)', 'name'],
		['invalid new project: visibility "": a new repository takes one of [private public]', 'visibility'],
		['invalid new project: license "x": a new repository takes one of [gpl-3.0 mit apache-2.0 none]', 'license'],
		['invalid new project: description must be one line of at most 350 characters, not starting with -', 'description'],
		['invalid new project: title must be one line of at most 100 characters, not starting with -', 'title'],
		['invalid new project: parent "x" is not a configured project', 'parent'],
		['invalid new project: agent_configs "a b" is not an AgentConfig name (a-z 0-9 -)', 'agentConfigs'],
		['invalid new project: ci_checks "t" is named twice', 'ciChecks']
	])('puts %j beside its field', (message, field) => {
		expect(refusedField(message)).toEqual({ field, text: message.slice('invalid new project: '.length) });
	});

	it.each(['database unavailable', 'bad command: no agent "retired"', 'invalid new project: something new'])('gives %j no field', (message) => {
		expect(refusedField(message)).toBeNull();
	});

	it('says what happens next', () => {
		expect(onboardedMessage('sperano/courge', 'hollingsworth', true, false)).toBe(
			"The task “Onboard sperano/courge” is on its way to hollingsworth: its agent starts once Gordon has created it. The agent opens the declaration pull request; merge it and the deployment's onboard runner creates the project."
		);
		expect(onboardedMessage('sperano/courge', 'hollingsworth', false, false)).toContain('it waits in the backlog until you start it');
		expect(onboardedMessage('sperano/courge', 'hollingsworth', true, true)).toBe(
			'Gordon already had the onboarding of sperano/courge from an earlier attempt: anything changed since was not sent.'
		);
	});
});
