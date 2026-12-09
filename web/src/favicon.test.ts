// index.html's favicon is Gordon's 8-bit portrait, the one its thread avatar shows.
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import { avatarURL } from './lib/avatar';

const html = readFileSync(join(process.cwd(), 'index.html'), 'utf8');

describe('index.html favicon', () => {
	it("links Gordon's avatar as the page icon", () => {
		const doc = new DOMParser().parseFromString(html, 'text/html');
		const icons = [...doc.querySelectorAll<HTMLLinkElement>('link[rel="icon"]')];
		expect(icons.map((l) => [l.getAttribute('href'), l.getAttribute('type')])).toEqual([
			[avatarURL('gordon'), 'image/png']
		]);
	});
});
