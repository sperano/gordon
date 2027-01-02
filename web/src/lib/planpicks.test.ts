import { describe, expect, it } from 'vitest';
import { OPTIONS } from './newtask.fixture';
import type { PlanChoices, PlanRevision } from './plan';
import {
	approvalChoices,
	inheritedChoices,
	NO_PICKS,
	pickAgent,
	pickedAgent,
	pickedChoices,
	picksFor,
	planApprovalChoices
} from './planpicks';

/** gordon: gpt-sol by default; claude-opus low..max, gpt-sol low..xhigh, deepseek none. */
const GORDON = OPTIONS[0];

const REVISION: PlanChoices = { agent: 'claude-opus', effort: 'max', cores: null, memory: 'memory:4' };

function choices(over: Partial<PlanChoices> = {}): PlanChoices {
	return { ...NO_PICKS, ...over };
}

describe('picksFor', () => {
	it('gives the picks made on the revision asked for', () => {
		expect(picksFor({ revision: 2, choices: choices({ agent: 'gpt-sol' }) }, 2)).toEqual(choices({ agent: 'gpt-sol' }));
	});

	it('gives no pick for another revision, or when none was made', () => {
		expect(picksFor({ revision: 1, choices: choices({ agent: 'gpt-sol' }) }, 2)).toEqual(NO_PICKS);
		expect(picksFor(null, 1)).toEqual(NO_PICKS);
	});
});

describe('pickedChoices', () => {
	it('takes each pick over the revision’s choice, and the revision’s where none is picked', () => {
		expect(pickedChoices(REVISION, choices({ agent: 'gpt-sol', cores: 'cores:8' }))).toEqual({
			agent: 'gpt-sol',
			effort: 'max',
			cores: 'cores:8',
			memory: 'memory:4'
		});
	});
});

describe('inheritedChoices', () => {
	it('takes the revision’s choice, else the task’s own', () => {
		const own = { agent: 'gpt-sol', effort: 'high', cores: 'cores:2', memory: null };
		expect(inheritedChoices(choices({ agent: 'claude-opus' }), own)).toEqual({
			agent: 'claude-opus',
			effort: 'high',
			cores: 'cores:2',
			memory: null
		});
	});
});

describe('pickedAgent', () => {
	it('is the picked agent, else the revision’s, else the project’s default', () => {
		expect(pickedAgent(REVISION, choices({ agent: 'gpt-sol' }), GORDON)).toBe('gpt-sol');
		expect(pickedAgent(REVISION, NO_PICKS, GORDON)).toBe('claude-opus');
		expect(pickedAgent(NO_PICKS, NO_PICKS, GORDON)).toBe('gpt-sol');
	});

	it('is empty with no agent anywhere and no project options', () => {
		expect(pickedAgent(NO_PICKS, NO_PICKS, undefined)).toBe('');
	});
});

describe('pickAgent', () => {
	it('keeps the effort the new agent accepts', () => {
		expect(pickAgent(choices({ agent: 'claude-opus', effort: 'high' }), NO_PICKS, GORDON, 'gpt-sol')).toEqual(
			choices({ agent: 'gpt-sol' })
		);
	});

	it('falls back to the new agent’s first effort when it does not accept the current one', () => {
		expect(pickAgent(REVISION, NO_PICKS, GORDON, 'gpt-sol')).toEqual(choices({ agent: 'gpt-sol', effort: 'low' }));
	});

	it('checks a picked effort, not only the revision’s', () => {
		expect(pickAgent(NO_PICKS, choices({ effort: 'max' }), GORDON, 'gpt-sol')).toEqual(
			choices({ agent: 'gpt-sol', effort: 'low' })
		);
	});

	it('picks the first effort when none is set, the inherited default being no accepted one', () => {
		expect(pickAgent(NO_PICKS, NO_PICKS, GORDON, 'claude-opus')).toEqual(choices({ agent: 'claude-opus', effort: 'low' }));
	});

	it('leaves the effort unpicked for an agent that lists none', () => {
		expect(pickAgent(REVISION, choices({ effort: 'max' }), GORDON, 'deepseek')).toEqual(choices({ agent: 'deepseek' }));
	});
});

describe('approvalChoices', () => {
	it('sends each pick that differs from the revision, null for the rest', () => {
		const picks = choices({ agent: 'claude-opus', effort: 'low', cores: 'cores:8' });
		expect(approvalChoices(REVISION, picks)).toEqual({ agent: null, effort: 'low', cores: 'cores:8', memory: null });
	});

	it('sends a memory pick that differs from the revision’s', () => {
		expect(approvalChoices(REVISION, choices({ memory: 'memory:8' }))).toEqual(choices({ memory: 'memory:8' }));
	});

	it('sends no memory pick equal to the revision’s', () => {
		expect(approvalChoices(REVISION, choices({ memory: 'memory:4' }))).toEqual(NO_PICKS);
	});

	it('sends nothing without picks', () => {
		expect(approvalChoices(REVISION, NO_PICKS)).toEqual(NO_PICKS);
	});
});

describe('planApprovalChoices', () => {
	const plan = { shape: 'TASK', task: REVISION } as PlanRevision;

	it('gives a one-task plan’s overrides', () => {
		expect(planApprovalChoices(plan, choices({ agent: 'gpt-sol' }))).toEqual(choices({ agent: 'gpt-sol' }));
	});

	it('gives none for a children plan', () => {
		expect(planApprovalChoices({ ...plan, shape: 'CHILDREN', task: null }, choices({ agent: 'gpt-sol' }))).toBeUndefined();
	});
});
