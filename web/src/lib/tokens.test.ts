// The theme's tokens, read from app.css: every color resolves to a
// color in both schemes, every token a component uses exists, and every
// pair the pages draw passes WCAG AA in both schemes and every palette.
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import { PARENT_TONES } from './board';
import { contrast } from './contrast';
import { DEFAULT_PALETTE, PALETTES, type Palette } from './palette';

// vitest runs from web/ (npm test).
const SRC = join(process.cwd(), 'src');
const css = readFileSync(join(SRC, 'app.css'), 'utf8');

// WCAG AA: text, and large text or graphical objects (marks, borders,
// the focus ring).
const TEXT = 4.5;
const GRAPHIC = 3;

type Scheme = 'light' | 'dark';
const SCHEMES: Scheme[] = ['light', 'dark'];

const DECLARATION = /^\s*(--color-[a-z0-9-]+):\s*(.+);$/gm;
const PAIR = /^light-dark\((#[0-9a-f]{6}),\s*(#[0-9a-f]{6})\)$/;
const ALIAS = /^var\((--color-[a-z0-9-]+)\)$/;

// Every custom property app.css declares, colors or not.
const ANY_DECLARATION = /^\s*(--[a-z0-9-]+):/gm;
const allDeclared = new Set([...css.matchAll(ANY_DECLARATION)].map((m) => m[1]));

const colors = (block: string) => new Map([...block.matchAll(DECLARATION)].map((m) => [m[1], m[2]]));

// The :root block's colors: the default palette.
const ROOT = /^:root \{$([\s\S]*?)^\}$/m;
const declared = colors(ROOT.exec(css)?.[1] ?? '');

// Each palette's overrides, by palette.
const PALETTE_BLOCK = /^:root\[data-palette='([a-z]+)'\] \{$([\s\S]*?)^\}$/gm;
const paletteBlocks = [...css.matchAll(PALETTE_BLOCK)].map((m): [string, Map<string, string>] => [m[1], colors(m[2])]);
const overrides = new Map(paletteBlocks);

// The colors a palette tints; every other color (the status, diff,
// chart series and parent tones) stays the same in every palette.
const TINTED = [
	'--color-bg',
	'--color-surface',
	'--color-surface-sunken',
	'--color-fg',
	'--color-muted',
	'--color-border',
	'--color-control-border',
	'--color-hover',
	'--color-selected',
	'--color-link',
	'--color-focus',
	'--color-shadow',
	'--color-accent',
	'--color-on-accent',
	'--color-nav-bg',
	'--color-nav-fg',
	'--color-nav-muted',
	'--color-nav-hover',
	'--color-nav-current',
	'--color-nav-focus',
	'--color-code-bg',
	'--color-chart-grid'
];

function resolve(name: string, scheme: Scheme, palette: Palette = DEFAULT_PALETTE, seen: string[] = []): string {
	const value = overrides.get(palette)?.get(name) ?? declared.get(name);
	if (value === undefined) {
		throw new Error(`${[...seen, name].join(' -> ')}: not declared`);
	}
	const pair = PAIR.exec(value);
	if (pair) {
		return scheme === 'light' ? pair[1] : pair[2];
	}
	const alias = ALIAS.exec(value);
	if (alias && !seen.includes(alias[1])) {
		return resolve(alias[1], scheme, palette, [...seen, name]);
	}
	throw new Error(`${name}: ${value} is neither light-dark(#light, #dark) nor var(--color-...)`);
}

function sources(dir: string): string[] {
	return readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
		e.isDirectory() ? sources(join(dir, e.name)) : /\.(svelte|css)$/.test(e.name) ? [join(dir, e.name)] : []
	);
}

describe('color tokens', () => {
	it('declares the colors', () => {
		expect(declared.size).toBeGreaterThan(0);
	});

	it.each([...declared.keys()])('%s resolves in both schemes', (name) => {
		for (const scheme of SCHEMES) {
			expect(resolve(name, scheme)).toMatch(/^#[0-9a-f]{6}$/);
		}
	});

	it('defines every token the components use', () => {
		const used = sources(SRC).flatMap((f) =>
			[...readFileSync(f, 'utf8').matchAll(/var\((--[a-z0-9-]+)/g)].map((m) => `${f}: ${m[1]}`)
		);
		expect(used.some((u) => u.endsWith(': --color-fg'))).toBe(true);
		expect(used.some((u) => u.endsWith(': --space-2'))).toBe(true);
		expect(used.filter((u) => !allDeclared.has(u.split(': ')[1]))).toEqual([]);
	});

	it('reads non-color tokens as declared', () => {
		expect(allDeclared.has('--space-2')).toBe(true);
		expect(allDeclared.has('--nav-width')).toBe(true);
	});

	it('declares one block for each palette but the default', () => {
		expect(paletteBlocks.map(([p]) => p)).toEqual(PALETTES.filter((p) => p !== DEFAULT_PALETTE));
	});

	it.each(paletteBlocks)('%s overrides only declared colors, each a light-dark pair', (_, block) => {
		expect(block.size).toBeGreaterThan(0);
		for (const [name, value] of block) {
			expect(declared.has(name), name).toBe(true);
			expect(value, name).toMatch(PAIR);
		}
	});

	it.each(paletteBlocks)('%s overrides exactly the tinted colors, no tone', (_, block) => {
		expect([...block.keys()].sort()).toEqual([...TINTED].sort());
	});

	it('lets data-theme override the system scheme', () => {
		expect(css).toMatch(/:root\s*\{\s*color-scheme: light dark;/);
		expect(css).toMatch(/:root\[data-theme='light'\]\s*\{\s*color-scheme: light;\s*\}/);
		expect(css).toMatch(/:root\[data-theme='dark'\]\s*\{\s*color-scheme: dark;\s*\}/);
	});
});

const TONES = ['neutral', 'info', 'success', 'warning', 'attention', 'danger', 'running', 'merged', 'pending'];
const STATUSES = ['backlog', 'queued', 'running', 'waiting-on-you', 'review', 'ready-to-merge', 'done', 'wont-do'];
const PARENTS = Array.from({ length: PARENT_TONES }, (_, i) => i + 1);
const CHARTS = ['event', 'running', 'waiting', 'review', 'success', 'failure', 'merged', 'unknown', 'selected', 'cursor'];

// [foreground, background, minimum ratio]
const PAIRS: [string, string, number][] = [
	...['bg', 'surface', 'surface-sunken', 'hover', 'selected', 'code-bg'].map(
		(bg): [string, string, number] => ['fg', bg, TEXT]
	),
	...['bg', 'surface', 'surface-sunken', 'hover'].map((bg): [string, string, number] => ['muted', bg, TEXT]),
	['link', 'bg', TEXT],
	['link', 'surface', TEXT],
	// A task link in the settings page's ask lane card.
	['link', 'surface-sunken', TEXT],
	// A user message of a run's conversation.
	['fg', 'info-bg', TEXT],
	['muted', 'info-bg', TEXT],
	['link', 'info-bg', TEXT],
	// A notification toast: its text, kind and project, task link,
	// dismiss button, and its edge on the page.
	['fg', 'toast-bg', TEXT],
	['muted', 'toast-bg', TEXT],
	['link', 'toast-bg', TEXT],
	['focus', 'toast-bg', GRAPHIC],
	['control-border', 'toast-bg', GRAPHIC],
	['toast-border', 'bg', GRAPHIC],
	['toast-border', 'surface', GRAPHIC],
	['on-accent', 'accent', TEXT],
	['accent', 'surface', GRAPHIC],
	// The board column that takes the dragged task.
	['accent', 'surface-sunken', GRAPHIC],
	// Why a relation is not sent, in the relation pickers' panel.
	['danger', 'surface-sunken', TEXT],
	['control-border', 'surface', GRAPHIC],
	['focus', 'bg', GRAPHIC],
	['focus', 'surface', GRAPHIC],
	// The run inspector's selected event row.
	['focus', 'info-bg', GRAPHIC],
	['nav-fg', 'nav-bg', TEXT],
	['nav-fg', 'nav-hover', TEXT],
	['nav-fg', 'nav-current', TEXT],
	['nav-muted', 'nav-bg', TEXT],
	['nav-focus', 'nav-bg', GRAPHIC],
	...TONES.flatMap((t): [string, string, number][] => [
		[t, `${t}-bg`, TEXT],
		[t, 'surface', TEXT]
	]),
	...STATUSES.map((s): [string, string, number] => [`status-${s}`, `status-${s}-bg`, TEXT]),
	// The filled done pill, on the pages and board columns it sits on.
	...['surface', 'surface-sunken', 'bg'].map((bg): [string, string, number] => ['status-done-bg', bg, GRAPHIC]),
	...['add', 'del', 'hunk'].map((d): [string, string, number] => [`diff-${d}`, `diff-${d}-bg`, TEXT]),
	...CHARTS.map((c): [string, string, number] => [`chart-${c}`, 'surface', GRAPHIC]),
	// The memory meter's marks on its track.
	...['anon', 'file', 'shmem', 'other', 'used'].map((m): [string, string, number] => [`meter-${m}`, 'meter-track', GRAPHIC]),
	// A minted token's QR code: its dark modules on its light square.
	['qr-dark', 'qr-light', TEXT],
	// The board's parent stripes, on a card.
	...PARENTS.map((p): [string, string, number] => [`parent-${p}`, 'surface', GRAPHIC])
];

const SCHEME_PALETTES = SCHEMES.flatMap((s) => PALETTES.map((p): [Scheme, Palette] => [s, p]));

describe.each(SCHEME_PALETTES)('%s scheme, %s palette contrast', (scheme, palette) => {
	it.each(PAIRS)('%s on %s reaches %s:1', (fg, bg, min) => {
		const ratio = contrast(resolve(`--color-${fg}`, scheme, palette), resolve(`--color-${bg}`, scheme, palette));
		expect(ratio).toBeGreaterThanOrEqual(min);
	});
});

describe.each(SCHEMES)('%s scheme status tones', (scheme) => {
	const tone = (s: string) => [resolve(`--color-status-${s}`, scheme), resolve(`--color-status-${s}-bg`, scheme)];

	it('gives every status its own text and background pair', () => {
		const pairs = STATUSES.map((s) => tone(s).join(' on '));
		expect(new Set(pairs).size).toBe(STATUSES.length);
	});

	it('gives done a background no other status uses', () => {
		const [, doneBg] = tone('done');
		const others = STATUSES.filter((s) => s !== 'done').map((s) => tone(s)[1]);
		expect(others).not.toContain(doneBg);
	});
});
