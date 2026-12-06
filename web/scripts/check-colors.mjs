// Fails when a colour is written anywhere under src/ or in index.html but
// src/app.css, the one theme: a hex colour in any file, or a colour function
// (rgb(), hsl(), light-dark()...) in a .svelte, .css, .html or .ts file.
// Components use the tokens (var(--color-...)). A '#' that starts a numeric
// character reference (&#169;) or a fragment (href="#bad", url(#add)) is not
// a colour.
import { readdirSync, readFileSync } from 'node:fs';
import { join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';

export const THEME_FILE = 'src/app.css';

const HEX = /(?<!&|href=["']?|url\(["']?)#(?:[0-9a-fA-F]{8}|[0-9a-fA-F]{6}|[0-9a-fA-F]{3,4})\b/g;
const FUNCTION = /\b(?:rgba?|hsla?|hwb|lab|lch|oklab|oklch|color|light-dark)\(/g;
const FUNCTION_FILES = /\.(?:svelte|css|html|ts)$/;
// Tests compare and parse colours on purpose.
const SKIPPED = /\.test\.ts$/;

/**
 * The colours written in one file, as "path:line: match".
 * @param {string} path the file's path relative to web/
 * @param {string} text its content
 * @returns {string[]}
 */
export function findColors(path, text) {
	if (path === THEME_FILE || SKIPPED.test(path)) {
		return [];
	}
	/** @type {string[]} */
	const found = [];
	text.split('\n').forEach((line, i) => {
		const matches = [...line.matchAll(HEX)];
		if (FUNCTION_FILES.test(path)) {
			matches.push(...line.matchAll(FUNCTION));
		}
		for (const m of matches) {
			found.push(`${path}:${i + 1}: ${m[0]}`);
		}
	});
	return found;
}

/**
 * Every file under dir, as paths relative to root, sorted.
 * @param {string} root
 * @param {string} dir
 * @returns {string[]}
 */
function files(root, dir) {
	return readdirSync(join(root, dir), { withFileTypes: true })
		.flatMap((e) => (e.isDirectory() ? files(root, join(dir, e.name)) : [join(dir, e.name)]))
		.sort();
}

/**
 * The colours written outside the theme under root's src/ and index.html.
 * @param {string} root web/
 * @returns {string[]}
 */
export function check(root) {
	return [...files(root, 'src'), 'index.html'].flatMap((p) =>
		findColors(relative(root, join(root, p)), readFileSync(join(root, p), 'utf8'))
	);
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
	const found = check(fileURLToPath(new URL('..', import.meta.url)));
	if (found.length > 0) {
		console.error(`colours outside ${THEME_FILE} (use a var(--color-...) token):\n${found.join('\n')}`);
		process.exit(1);
	}
}
