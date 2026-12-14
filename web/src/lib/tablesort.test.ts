import { describe, expect, it } from 'vitest';
import { ariaSort, compareValues } from './tablesort';

describe('ariaSort', () => {
	it('marks the sorted column with its direction, and no other', () => {
		expect(ariaSort({ column: 'a', direction: 'asc' }, 'a')).toBe('ascending');
		expect(ariaSort({ column: 'a', direction: 'desc' }, 'a')).toBe('descending');
		expect(ariaSort({ column: 'a', direction: 'asc' }, 'b')).toBeUndefined();
	});
});

describe('compareValues', () => {
	it('compares numbers by value, not as text', () => {
		expect(compareValues(9, 10)).toBeLessThan(0);
		expect(compareValues(10, 10)).toBe(0);
	});

	it('compares text by locale', () => {
		expect(compareValues('b', 'a')).toBeGreaterThan(0);
		expect(compareValues('a', 'a')).toBe(0);
	});
});
