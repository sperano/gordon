import { describe, expect, it } from 'vitest';
import { withoutRedundantCreationAsk } from './creationask';
import { entry, thread } from './thread.fixture';

const task = { ...thread().task, id: '5000', mode: 'ASK' as const, title: 'Why is the build red?' };
const creationAsk = entry(1, {
	source: 'gordon',
	kind: 'owner_message',
	detail: 'ask',
	body: task.title,
	key: 'command/task/5000/gordon-new-task'
});

describe('withoutRedundantCreationAsk', () => {
	it("hides a description-less ask task's title-only creation ask", () => {
		expect(withoutRedundantCreationAsk(task, [creationAsk])).toEqual([]);
	});

	it('shows a creation ask built from a description', () => {
		const described = { ...creationAsk, body: 'Investigate why the nightly build is red.' };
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
		const created = entry(0, { kind: 'task_created', detail: task.title, body: '' });
		const renamed = { ...task, title: 'Investigate the red build' };
		expect(withoutRedundantCreationAsk(renamed, [created, creationAsk])).toEqual([created]);
	});
});
