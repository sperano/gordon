import { describe, expect, it } from 'vitest';
import { createdMessage, createVariables, draftProblem, emptyDraft, PLAN_NOW, planNowOffered, type Draft } from './newtask';
import { OPTIONS } from './newtask.fixture';

const DRAFT: Draft = { ...emptyDraft(OPTIONS, 'gordon'), title: '', description: "let's translate gordon\nto italian" };

describe('planning now', () => {
	it('sends planNow and neither a mode, a send nor an ops target', () => {
		const v = createVariables({ ...DRAFT, mode: 'OPS', opsTarget: 'AWS', agent: 'claude-opus' }, 'k', PLAN_NOW);
		expect(v.fields).toEqual({ planNow: true, agent: 'claude-opus', local: false, manualSteps: false, autoMerge: true });
		expect(v.title).toBe("let's translate gordon");
		expect(v.description).toBe("let's translate gordon\nto italian");
	});

	it('is offered only in a project with an ask lane, as asking first is', () => {
		expect(planNowOffered(OPTIONS[0])).toBe(true);
		expect(planNowOffered(OPTIONS[1])).toBe(false);
		expect(planNowOffered(undefined)).toBe(false);
	});

	it('takes a description without a title, and says why a draft cannot be planned now', () => {
		expect(draftProblem(DRAFT, OPTIONS, PLAN_NOW)).toBe('');
		expect(draftProblem({ ...DRAFT, mode: 'OPS', opsTarget: 'CLUSTER' }, OPTIONS, PLAN_NOW)).toBe(
			'Plan makes a code task: make it a code change.'
		);
		expect(draftProblem({ ...DRAFT, description: ' \n ' }, OPTIONS, PLAN_NOW)).toBe('Write the idea.');
		expect(draftProblem({ ...DRAFT, project: 'wiki' }, OPTIONS, PLAN_NOW)).toBe('wiki has no chat lane: Plan needs one.');
		const orphan = [{ ...OPTIONS[0], defaultAgent: null }];
		expect(draftProblem(DRAFT, orphan, PLAN_NOW)).toBe('gordon has no default agent: pick one.');
		expect(draftProblem({ ...DRAFT, project: 'gone' }, OPTIONS, PLAN_NOW)).toBe('Pick a project.');
	});

	it('says the project Session drafts a plan', () => {
		expect(createdMessage('T', 'gordon', PLAN_NOW, false)).toBe(
			'“T” is on its way to gordon: its project Session drafts a plan for you to review. It shows on the board once Gordon has created it.'
		);
	});
});
