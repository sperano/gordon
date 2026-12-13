import { describe, expect, it } from 'vitest';
import { GLOBAL_SHORTCUTS } from './shortcuts';

describe('GLOBAL_SHORTCUTS', () => {
	it('lists each global key once, in the navigation order', () => {
		expect(GLOBAL_SHORTCUTS.map((s) => s.keys)).toEqual(['i', '/', 'b', 'Shift+B', 'p', '?', 'c', 'n']);
	});
});
