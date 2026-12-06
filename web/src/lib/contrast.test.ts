import { describe, expect, it } from 'vitest';
import { contrast, luminance } from './contrast';

describe('luminance', () => {
	it('is 0 for black and 1 for white', () => {
		expect(luminance('#000000')).toBe(0);
		expect(luminance('#FFFFFF')).toBeCloseTo(1, 10);
	});

	it('refuses anything but #rrggbb', () => {
		expect(() => luminance('#fff')).toThrow('not a #rrggbb colour: #fff');
		expect(() => luminance('red')).toThrow('not a #rrggbb colour: red');
	});
});

describe('contrast', () => {
	it('is 21 for black on white, either way round', () => {
		expect(contrast('#000000', '#ffffff')).toBeCloseTo(21, 10);
		expect(contrast('#ffffff', '#000000')).toBeCloseTo(21, 10);
	});

	it('is 1 for a colour on itself', () => {
		expect(contrast('#1f5f9e', '#1f5f9e')).toBe(1);
	});

	it('matches the WCAG reference ratio of #767676 on white', () => {
		// The lightest grey that passes AA for text on white: 4.54:1.
		expect(contrast('#767676', '#ffffff')).toBeCloseTo(4.54, 2);
	});
});
