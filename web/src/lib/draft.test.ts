import { describe, expect, it } from 'vitest';
import { draftOf, type CurrentIdea } from './draft';
import type { PlanApproval } from './plan';

const CURRENT: CurrentIdea = { title: 'Add retry with backoff', description: 'The brief.', format: 'MARKDOWN' };

const APPLIED: PlanApproval = {
	revision: 2,
	approvedAt: '2026-12-28T00:00:00Z',
	resolved: [],
	applied: true,
	originalTitle: 'retry please',
	originalDescription: '<p>calls fail</p>',
	originalDescriptionFormat: 'HTML'
};

describe('draftOf', () => {
	it("is the task's own title and description without an approval", () => {
		expect(draftOf(CURRENT, null)).toEqual({ ...CURRENT, replacedBy: null });
	});

	it("is the task's own while the approval is not applied", () => {
		const pending = { ...APPLIED, applied: false, originalTitle: null, originalDescription: null, originalDescriptionFormat: null };
		expect(draftOf(CURRENT, pending)).toEqual({ ...CURRENT, replacedBy: null });
	});

	it("is the applied approval's original title and description, replaced by its revision", () => {
		expect(draftOf(CURRENT, APPLIED)).toEqual({
			title: 'retry please',
			description: '<p>calls fail</p>',
			format: 'HTML',
			replacedBy: 2
		});
	});

	it('has no description when the original had none', () => {
		const bare = { ...APPLIED, originalDescription: null, originalDescriptionFormat: null };
		expect(draftOf(CURRENT, bare)).toEqual({ title: 'retry please', description: null, format: 'MARKDOWN', replacedBy: 2 });
	});
});
