// WCAG 2 contrast between two sRGB colours written #rrggbb.

const HEX_COLOUR = /^#([0-9a-f]{2})([0-9a-f]{2})([0-9a-f]{2})$/i;
// The sRGB transfer function's linear segment and the WCAG flare term.
const LINEAR_LIMIT = 0.04045;
const LINEAR_SLOPE = 12.92;
const GAMMA_OFFSET = 0.055;
const GAMMA_SCALE = 1.055;
const GAMMA = 2.4;
const FLARE = 0.05;
const CHANNEL_MAX = 255;
// Rec. 709 luminance weights.
const WEIGHTS = [0.2126, 0.7152, 0.0722];

/** The relative luminance of a #rrggbb colour. */
export function luminance(hex: string): number {
	const m = HEX_COLOUR.exec(hex);
	if (!m) {
		throw new Error(`not a #rrggbb colour: ${hex}`);
	}
	return m
		.slice(1)
		.map((h) => parseInt(h, 16) / CHANNEL_MAX)
		.map((c) => (c <= LINEAR_LIMIT ? c / LINEAR_SLOPE : ((c + GAMMA_OFFSET) / GAMMA_SCALE) ** GAMMA))
		.reduce((sum, c, i) => sum + c * WEIGHTS[i], 0);
}

/** The contrast ratio of two #rrggbb colours, from 1 to 21. */
export function contrast(a: string, b: string): number {
	const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
	return (hi + FLARE) / (lo + FLARE);
}
