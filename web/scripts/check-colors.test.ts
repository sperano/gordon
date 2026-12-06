import { describe, expect, it } from 'vitest';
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
});

describe('check', () => {
	// vitest runs from web/ (npm test).
	it('finds no colour outside the theme in this app', () => {
		expect(check(process.cwd())).toEqual([]);
	});
});
