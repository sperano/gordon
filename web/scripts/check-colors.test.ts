import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { afterEach, describe, expect, it } from 'vitest';
import { check, findColors, THEME_FILE } from './check-colors.mjs';

describe('findColors', () => {
	it('allows any colour in the theme file', () => {
		expect(findColors(THEME_FILE, '--color-bg: light-dark(#ffffff, rgb(0 0 0));')).toEqual([]);
	});

	it('reports hex colours with their line, in any file', () => {
		expect(findColors('src/lib/a.svelte', 'a\n  color: #fff;\n  fill: #12345678;')).toEqual([
			'src/lib/a.svelte:2: #fff',
			'src/lib/a.svelte:3: #12345678'
		]);
		expect(findColors('src/data.json', '"c": "#abcdef"')).toEqual(['src/data.json:1: #abcdef']);
	});

	it('reports colour functions in styles, markup and code', () => {
		expect(findColors('src/x.css', 'a { color: rgb(1 2 3); }')).toEqual(['src/x.css:1: rgb(']);
		expect(findColors('src/x.ts', 'const c = "oklch(0.5 0.1 200)";')).toEqual(['src/x.ts:1: oklch(']);
		expect(findColors('index.html', '<p style="color: light-dark(red, blue)">')).toEqual([
			'index.html:1: light-dark('
		]);
	});

	it('leaves colour functions alone in other files and tests', () => {
		expect(findColors('src/notes.md', 'rgb(1 2 3)')).toEqual([]);
		expect(findColors('src/lib/tokens.test.ts', 'expect(c).toBe("#ffffff")')).toEqual([]);
	});

	it('does not take tokens or ids for colours', () => {
		expect(findColors('src/App.svelte', 'color: var(--color-fg); <a href="#main">')).toEqual([]);
	});

	it('does not take character references or fragments for colours', () => {
		expect(findColors('src/App.svelte', '<p>&#169; &#8212;</p>')).toEqual([]);
		expect(findColors('index.html', `<a href="#bad">x</a><a href='#add'>y</a><a href=#fed>z</a>`)).toEqual([]);
		expect(findColors('src/Chart.svelte', '<path fill="url(#add)" stroke="url(\'#bad\')" />')).toEqual([]);
	});

	it('still reports a colour next to a reference', () => {
		expect(findColors('src/App.svelte', '<p style="color: #bad">&#169;</p>')).toEqual(['src/App.svelte:1: #bad']);
	});
});

describe('check', () => {
	let root = '';
	afterEach(() => {
		if (root) {
			rmSync(root, { recursive: true, force: true });
			root = '';
		}
	});

	it('reports colours under src/ and in index.html, but not the theme or other directories', () => {
		root = mkdtempSync(join(tmpdir(), 'check-colors-'));
		mkdirSync(join(root, 'src', 'lib'), { recursive: true });
		mkdirSync(join(root, 'public'));
		writeFileSync(join(root, THEME_FILE), '--color-bg: light-dark(#ffffff, #000000);');
		writeFileSync(join(root, 'src', 'lib', 'a.svelte'), 'ok\ncolor: #abcdef;');
		writeFileSync(join(root, 'index.html'), '<p style="color: rgb(1 2 3)">');
		writeFileSync(join(root, 'public', 'x.css'), 'a { color: #fff; }');
		expect(check(root)).toEqual(['src/lib/a.svelte:2: #abcdef', 'index.html:1: rgb(']);
	});

	// vitest runs from web/ (npm test).
	it('finds no colour outside the theme in this app', () => {
		expect(check(process.cwd())).toEqual([]);
	});
});
