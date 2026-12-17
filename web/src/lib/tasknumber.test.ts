import { describe, expect, it } from 'vitest';
import { taskNumber } from './tasknumber';

describe('taskNumber', () => {
	it('is the Gordon id', () => {
		expect(taskNumber({ id: '128736' })).toBe('#128736');
	});
});
