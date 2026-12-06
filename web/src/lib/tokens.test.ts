// The theme's colour tokens, read from app.css: every one resolves to a
// colour in both schemes, every token a component uses exists, and every
// pair the pages draw passes WCAG AA in both schemes.
import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import { contrast } from './contrast';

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

const declared = new Map([...css.matchAll(DECLARATION)].map((m) => [m[1], m[2]]));

function resolve(name: string, scheme: Scheme, seen: string[] = []): string {
	const value = declared.get(name);
	if (value === undefined) {
		throw new Error(`${[...seen, name].join(' -> ')}: not declared`);
	}
	const pair = PAIR.exec(value);
	if (pair) {
		return scheme === 'light' ? pair[1] : pair[2];
	}
	const alias = ALIAS.exec(value);
	if (alias && !seen.includes(alias[1])) {
		return resolve(alias[1], scheme, [...seen, name]);
	}
	throw new Error(`${name}: ${value} is neither light-dark(#light, #dark) nor var(--color-...)`);
}

function sources(dir: string): string[] {
	return readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
		e.isDirectory() ? sources(join(dir, e.name)) : /\.(svelte|css)$/.test(e.name) ? [join(dir, e.name)] : []
	);
}

describe('colour tokens', () => {
	it('declares the colours', () => {
		expect(declared.size).toBeGreaterThan(0);
	});

	it.each([...declared.keys()])('%s resolves in both schemes', (name) => {
		for (const scheme of SCHEMES) {
			expect(resolve(name, scheme)).toMatch(/^#[0-9a-f]{6}$/);
		}
	});

	it('defines every token the components use', () => {
		const used = sources(SRC).flatMap((f) =>
			[...readFileSync(f, 'utf8').matchAll(/var\((--color-[a-z0-9-]+)\)/g)].map((m) => `${f}: ${m[1]}`)
		);
		expect(used.length).toBeGreaterThan(0);
		expect(used.filter((u) => !declared.has(u.split(': ')[1]))).toEqual([]);
	});

	it('lets data-theme override the system scheme', () => {
		expect(css).toMatch(/:root\s*\{\s*color-scheme: light dark;/);
		expect(css).toMatch(/:root\[data-theme='light'\]\s*\{\s*color-scheme: light;\s*\}/);
		expect(css).toMatch(/:root\[data-theme='dark'\]\s*\{\s*color-scheme: dark;\s*\}/);
	});
});

const TONES = ['neutral', 'info', 'success', 'warning', 'attention', 'danger', 'running', 'merged'];
const STATUSES = ['backlog', 'queued', 'running', 'waiting-on-you', 'review', 'done', 'wont-do'];
const CHARTS = ['event', 'running', 'waiting', 'review', 'success', 'failure', 'merged', 'unknown', 'selected', 'cursor'];

// [foreground, background, minimum ratio]
const PAIRS: [string, string, number][] = [
	...['bg', 'surface', 'surface-sunken', 'hover', 'selected', 'code-bg'].map(
		(bg): [string, string, number] => ['fg', bg, TEXT]
	),
	...['bg', 'surface', 'surface-sunken', 'hover'].map((bg): [string, string, number] => ['muted', bg, TEXT]),
	['link', 'bg', TEXT],
	['link', 'surface', TEXT],
	['on-accent', 'accent', TEXT],
	['accent', 'surface', GRAPHIC],
	['control-border', 'surface', GRAPHIC],
	['focus', 'bg', GRAPHIC],
	['focus', 'surface', GRAPHIC],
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
	...['add', 'del', 'hunk'].map((d): [string, string, number] => [`diff-${d}`, `diff-${d}-bg`, TEXT]),
	...CHARTS.map((c): [string, string, number] => [`chart-${c}`, 'surface', GRAPHIC])
];

describe.each(SCHEMES)('%s scheme contrast', (scheme) => {
	it.each(PAIRS)('%s on %s reaches %s:1', (fg, bg, min) => {
		const ratio = contrast(resolve(`--color-${fg}`, scheme), resolve(`--color-${bg}`, scheme));
		expect(ratio).toBeGreaterThanOrEqual(min);
	});
});
