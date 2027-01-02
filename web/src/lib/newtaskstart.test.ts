import { describe, expect, it } from 'vitest';
import { createVariables, emptyDraft, type Draft } from './newtask';
import { OPTIONS } from './newtask.fixture';
import {
	draftSettings,
	initialStart,
	planText,
	planUnavailable,
	runText,
	settingsSummary,
	START_BUTTONS,
	START_SEND,
	withSettings
} from './newtaskstart';

const gordon = OPTIONS[0];
const wiki = OPTIONS[1];

function draft(over: Partial<Draft> = {}): Draft {
	return { ...emptyDraft(OPTIONS, 'gordon'), mode: 'DO', description: 'Fix it', ...over };
}

describe('START_SEND', () => {
	it('stores a draft for later: its mode, send false, no plan', () => {
		const { fields } = createVariables(draft(), 'k', START_SEND.draft);
		expect([fields.mode, fields.send, fields.planNow]).toEqual(['DO', false, undefined]);
	});

	it('plans: planNow, and neither mode nor send', () => {
		const { fields } = createVariables(draft({ agent: 'claude-opus', effort: 'max' }), 'k', START_SEND.plan);
		expect([fields.planNow, fields.mode, fields.send, fields.agent, fields.effort]).toEqual([true, undefined, undefined, 'claude-opus', 'max']);
	});

	it('runs: its mode, send true, and the ops target of an ops task', () => {
		const { fields } = createVariables(draft({ mode: 'OPS', opsTarget: 'AWS' }), 'k', START_SEND.run);
		expect([fields.mode, fields.send, fields.opsTarget, fields.planNow]).toEqual(['OPS', true, 'AWS', undefined]);
	});

	it('names the primary button for each choice', () => {
		expect(START_BUTTONS).toEqual({ draft: 'Create', plan: 'Create & plan', run: 'Create & run' });
	});
});

describe('planUnavailable', () => {
	it('is empty for a code task of a project with an ask lane', () => {
		expect(planUnavailable(draft(), gordon)).toBe('');
	});

	it('names the missing ask lane', () => {
		expect(planUnavailable(draft({ project: 'wiki' }), wiki)).toBe('wiki has no chat lane: Plan needs one.');
	});

	it('refuses an ops kind', () => {
		expect(planUnavailable(draft({ mode: 'OPS', opsTarget: 'CLUSTER' }), gordon)).toBe('Plan makes a code task: make it a code change.');
	});

	it('is empty for a project the options do not list', () => {
		expect(planUnavailable(draft(), undefined)).toBe('');
	});
});

describe('the cards', () => {
	it('opens on Plan where the project can plan, else Draft', () => {
		expect([initialStart(gordon), initialStart(wiki), initialStart(undefined)]).toEqual(['plan', 'draft', 'draft']);
	});

	it('names the Session and the agent', () => {
		expect(planText(gordon)).toBe('The gordon Session drafts a plan you approve.');
		expect(runText(draft(), gordon)).toBe('gpt-sol starts now. Settings below.');
		expect(runText(draft({ agent: 'deepseek' }), gordon)).toBe('deepseek starts now. Settings below.');
	});
});

describe('settingsSummary', () => {
	it('resolves every default', () => {
		expect(settingsSummary(draft(), gordon)).toBe('code change · gpt-sol · high · 2 cores · 16Gi');
	});

	it('names the ops kind, the chosen effort and the account of a runner that lists them', () => {
		const d = draft({ mode: 'OPS', opsTarget: 'AWS', agent: 'claude-opus', effort: 'max', cores: 'cores:8', memory: 'memory:4' });
		expect(settingsSummary(d, gordon)).toBe('ops · aws · claude-opus · max · 8 cores · 4Gi · primary');
		expect(settingsSummary({ ...d, account: 'secondary' }, gordon)).toBe('ops · aws · claude-opus · max · 8 cores · 4Gi · secondary');
	});

	it('leaves out the effort of an agent that takes none, and says default effort where nothing sets one', () => {
		expect(settingsSummary(draft({ agent: 'deepseek' }), gordon)).toBe('code change · deepseek · 2 cores · 16Gi');
		expect(settingsSummary(draft({ project: 'wiki' }), wiki)).toBe('code change · claude-opus · default effort · default cores · default · primary');
	});

	it("names a kind the project does not list by its mode, and a project the options do not list by the draft's own settings", () => {
		expect(settingsSummary(draft({ mode: 'ASK' }), gordon)).toBe('ask · gpt-sol · high · 2 cores · 16Gi');
		expect(settingsSummary(draft({ agent: 'claude-opus', cores: 'cores:8', memory: 'memory:4' }), undefined)).toBe(
			'code change · claude-opus · cores:8 · memory:4'
		);
	});
});

describe('withSettings', () => {
	it('round-trips the draft unchanged', () => {
		const d = draft({ agent: 'claude-opus', effort: 'low', local: true });
		expect(withSettings(d, draftSettings(d), OPTIONS)).toEqual(d);
	});

	it('takes the kind, settles a default back to none, and drops an effort the agent lacks', () => {
		const d = draft({ agent: 'claude-opus', effort: 'max' });
		const next = withSettings(d, { ...draftSettings(d), kind: 'OPS:CLUSTER', agent: 'gpt-sol', cores: 'cores:2', autoMerge: false }, OPTIONS);
		expect([next.mode, next.opsTarget, next.agent, next.effort, next.cores, next.autoMerge]).toEqual(['OPS', 'CLUSTER', '', '', '', false]);
	});

	it('makes a code task again from the code change kind', () => {
		const d = draft({ mode: 'OPS', opsTarget: 'AWS' });
		const next = withSettings(d, { ...draftSettings(d), kind: 'DO' }, OPTIONS);
		expect([next.mode, next.opsTarget]).toEqual(['DO', '']);
	});

	it('keeps the draft\'s kind for a kind the project does not offer', () => {
		const d = draft({ project: 'wiki' });
		expect(withSettings(d, { ...draftSettings(d), kind: 'OPS:AWS' }, OPTIONS).mode).toBe('DO');
	});
});
