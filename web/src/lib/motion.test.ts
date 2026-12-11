import { afterEach, describe, expect, it, vi } from 'vitest';
import { NOTICE_OUTRO_MS, noticeOutro } from './motion';

afterEach(() => {
	vi.unstubAllGlobals();
});

describe('noticeOutro', () => {
	it('collapses and fades a notice over the shared duration', () => {
		expect(noticeOutro(document.createElement('p')).duration).toBe(NOTICE_OUTRO_MS);
	});

	it('removes the notice without motion when reduced motion is preferred', () => {
		vi.stubGlobal('matchMedia', vi.fn(() => ({ matches: true })));
		expect(noticeOutro(document.createElement('p')).duration).toBe(0);
	});
});
