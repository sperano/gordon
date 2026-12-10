import { describe, expect, it } from 'vitest';
import { taskNumber } from './tasknumber';

describe('taskNumber', () => {
	it('is the Vikunja task number of a task that mirrors one', () => {
		expect(taskNumber({ id: '128736', vikunjaId: 2282 })).toBe('#2282');
	});

	it('is the Gordon id of a task only Gordon holds', () => {
		expect(taskNumber({ id: '208900', vikunjaId: null })).toBe('#208900');
	});
});
