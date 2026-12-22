import { describe, expect, it } from 'vitest';
import { modulesPath, qrDrawing, QUIET_ZONE } from './qr';
import { SECRET } from './apitokens.fixture';

// A finder pattern's top row: seven dark modules.
const finderRow = (x: number, y: number) => `M${x} ${y}h7v1h-7z`;

describe('modulesPath', () => {
	it('draws one subpath per horizontal run of dark modules', () => {
		expect(
			modulesPath([
				[true, true, false, true],
				[false, false, false, false],
				[false, true, true, true]
			])
		).toBe('M0 0h2v1h-2zM3 0h1v1h-1zM1 2h3v1h-3z');
	});

	it('draws nothing for an all-light grid', () => {
		expect(modulesPath([[false, false]])).toBe('');
	});
});

describe('qrDrawing', () => {
	it('draws a short text as a version 1 code inside its quiet zone', () => {
		const { size, path } = qrDrawing('hello');
		// Version 1 is 21 modules wide; the quiet zone adds 4 on each side.
		expect(size).toBe(21 + 2 * QUIET_ZONE);
		expect(path.startsWith(finderRow(QUIET_ZONE, QUIET_ZONE))).toBe(true);
		expect(path).toContain(finderRow(size - QUIET_ZONE - 7, QUIET_ZONE));
	});

	it('fits a token in a version 4 code at error correction M', () => {
		// 54 bytes: more than version 3-M's 42, within version 4-M's 62.
		expect(SECRET).toHaveLength(54);
		const { size, path } = qrDrawing(SECRET);
		expect(size).toBe(33 + 2 * QUIET_ZONE);
		expect(path.startsWith(finderRow(QUIET_ZONE, QUIET_ZONE))).toBe(true);
	});

	it('uses error correction M, not L, where the two pick different versions', () => {
		// 50 bytes: within version 3-L's 53 but over version 3-M's 42, so
		// only M needs version 4.
		const text = 'a'.repeat(50);
		expect(qrDrawing(text).size).toBe(33 + 2 * QUIET_ZONE);
	});
});
