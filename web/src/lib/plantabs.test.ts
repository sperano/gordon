import { describe, expect, it } from 'vitest';
import { defaultView, paneTabs, settlePane, shownRevision, tabOf, THREAD_VIEW, type PaneState } from './plantabs';

const REVISIONS = [{ revision: 1 }, { revision: 2 }, { revision: 3 }];

describe('paneTabs', () => {
	it('lists each revision, newest first, then the thread', () => {
		expect(paneTabs([{ revision: 2 }, { revision: 1 }, { revision: 3 }]).map((t) => [t.id, t.label])).toEqual([
			['plan-3', 'Plan v3'],
			['plan-2', 'Plan v2'],
			['plan-1', 'Plan v1'],
			['thread', 'Thread']
		]);
	});

	it('has no tabs without a plan', () => {
		expect(paneTabs([])).toEqual([]);
	});
});

describe('tabOf', () => {
	it('puts a comparison under its newer revision', () => {
		expect(tabOf({ kind: 'compare', revision: 3 })).toBe('plan-3');
		expect(tabOf({ kind: 'plan', revision: 2 })).toBe('plan-2');
		expect(tabOf(THREAD_VIEW)).toBe('thread');
	});
});

describe('defaultView', () => {
	it('opens the latest plan while it waits for the owner', () => {
		expect(defaultView({ revision: 3 }, null, false)).toEqual({
			kind: 'plan',
			revision: 3
		});
		expect(defaultView({ revision: 3 }, { revision: 2 }, false)).toEqual({
			kind: 'plan',
			revision: 3
		});
	});

	it('opens the thread once the latest is approved, for an archived task, and without a plan', () => {
		expect(defaultView({ revision: 3 }, { revision: 3 }, false)).toEqual(THREAD_VIEW);
		expect(defaultView({ revision: 3 }, null, true)).toEqual(THREAD_VIEW);
		expect(defaultView(null, null, false)).toEqual(THREAD_VIEW);
	});
});

describe('settlePane', () => {
	const plan3 = { kind: 'plan' as const, revision: 3 };

	it('takes the default on a first look', () => {
		expect(settlePane(null, REVISIONS, plan3)).toEqual({
			latest: 3,
			view: plan3
		});
	});

	it("keeps the owner's choice, the same object, while the latest revision stays", () => {
		const stored: PaneState = {
			latest: 3,
			view: { kind: 'plan', revision: 1 }
		};
		expect(settlePane(stored, REVISIONS, THREAD_VIEW)).toBe(stored);
	});

	it('keeps the thread chosen even where the default now opens the plan', () => {
		const stored: PaneState = { latest: 3, view: THREAD_VIEW };
		expect(settlePane(stored, REVISIONS, plan3)).toBe(stored);
	});

	it('takes the default again once a newer revision arrives', () => {
		const stored: PaneState = { latest: 2, view: THREAD_VIEW };
		expect(settlePane(stored, REVISIONS, plan3)).toEqual({
			latest: 3,
			view: plan3
		});
	});

	it('drops a view whose revision is gone, and a comparison without the revision before it', () => {
		expect(settlePane({ latest: 3, view: { kind: 'plan', revision: 4 } }, REVISIONS, THREAD_VIEW)).toEqual({
			latest: 3,
			view: THREAD_VIEW
		});
		expect(settlePane({ latest: 3, view: { kind: 'compare', revision: 2 } }, [{ revision: 2 }, { revision: 3 }], plan3)).toEqual({
			latest: 3,
			view: plan3
		});
	});

	it('keeps a comparison whose two revisions exist', () => {
		const stored: PaneState = {
			latest: 3,
			view: { kind: 'compare', revision: 3 }
		};
		expect(settlePane(stored, REVISIONS, THREAD_VIEW)).toBe(stored);
	});

	it('falls back to the thread for a default naming no revision', () => {
		expect(settlePane(null, REVISIONS, { kind: 'plan', revision: 9 })).toEqual({
			latest: 3,
			view: THREAD_VIEW
		});
	});

	it('shows the thread, for no revision, without a plan, and keeps that state once settled', () => {
		const settled = settlePane({ latest: 3, view: plan3 }, [], plan3);
		expect(settled).toEqual({ latest: 0, view: THREAD_VIEW });
		expect(settlePane(settled, [], THREAD_VIEW)).toBe(settled);
	});
});

describe('shownRevision', () => {
	it("is the plan or comparison's revision, the latest under the thread, none without a plan", () => {
		expect(shownRevision({ latest: 3, view: { kind: 'plan', revision: 1 } })).toBe(1);
		expect(shownRevision({ latest: 3, view: { kind: 'compare', revision: 2 } })).toBe(2);
		expect(shownRevision({ latest: 3, view: THREAD_VIEW })).toBe(3);
		expect(shownRevision({ latest: 0, view: THREAD_VIEW })).toBeUndefined();
	});
});
