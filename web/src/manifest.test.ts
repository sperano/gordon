// The web app manifest: linked from index.html with the session's
// cookie (forward auth redirects an anonymous fetch), and its icons are
// files of the build at the sizes it claims.
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';

const html = readFileSync(join(process.cwd(), 'index.html'), 'utf8');
const manifest = JSON.parse(readFileSync(join(process.cwd(), 'public', 'manifest.json'), 'utf8'));

/** A PNG's width and height, from its IHDR chunk. */
function pngSize(path: string): string {
	const b = readFileSync(join(process.cwd(), 'public', path));
	return `${b.readUInt32BE(16)}x${b.readUInt32BE(20)}`;
}

describe('the web app manifest', () => {
	it('is linked with credentials, beside the home screen icon', () => {
		const doc = new DOMParser().parseFromString(html, 'text/html');
		const link = doc.querySelector<HTMLLinkElement>('link[rel="manifest"]');
		expect([link?.getAttribute('href'), link?.getAttribute('crossorigin')]).toEqual([
			'/manifest.json',
			'use-credentials'
		]);
		expect(doc.querySelector('link[rel="apple-touch-icon"]')?.getAttribute('href')).toBe('/icon-192.png');
	});

	it('opens the app standalone over the whole site', () => {
		expect([manifest.start_url, manifest.scope, manifest.display]).toEqual(['/', '/', 'standalone']);
	});

	it('names icons of the sizes they are', () => {
		const icons = manifest.icons as { src: string; sizes: string }[];
		expect(icons.map((i) => i.sizes)).toEqual(['192x192', '512x512']);
		for (const icon of icons) {
			expect(pngSize(icon.src.slice(1))).toBe(icon.sizes);
		}
	});
});
