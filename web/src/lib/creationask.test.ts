import { describe, expect, it } from 'vitest';
import { withoutRedundantCreationAsk } from './creationask';
import { entry, thread } from './thread.fixture';

const task = { ...thread().task, id: '5000', mode: 'ASK' as const, title: 'Why is the build red?' };
const creationAsk = entry(1, {
	source: 'gordon',
	kind: 'owner_message',
	detail: 'ask',
	body: task.title,
	ref: 'creation/title-only',
	key: 'command/task/5000/gordon-new-task'
});

describe('withoutRedundantCreationAsk', () => {
	it("hides a description-less ask task's title-only creation ask", () => {
		expect(withoutRedundantCreationAsk(task, [creationAsk])).toEqual([]);
	});

	it('shows a creation ask built from a description', () => {
		const described = { ...creationAsk, body: 'Investigate why the nightly build is red.', ref: '' };
		expect(withoutRedundantCreationAsk(task, [described])).toEqual([described]);
	});

	it('shows a later ask whose text matches the title', () => {
		const later = { ...creationAsk, id: '2', key: 'command/task/5000/web-later' };
		expect(withoutRedundantCreationAsk(task, [later])).toEqual([later]);
	});

	it("shows another task's title-only creation ask", () => {
		const other = { ...creationAsk, key: 'command/task/6000/gordon-new-task' };
		expect(withoutRedundantCreationAsk(task, [other])).toEqual([other]);
	});

	it('hides the title-only creation ask after the task is renamed', () => {
		const renamed = { ...task, title: 'Investigate the red build' };
		expect(withoutRedundantCreationAsk(renamed, [creationAsk])).toEqual([]);
	});

	it('shows an explicit description that exactly matches the title', () => {
		const described = { ...creationAsk, ref: '' };
		expect(withoutRedundantCreationAsk(task, [described])).toEqual([described]);
	});
});
