// An imported comment's or description's HTML, made safe to show: parsed in an inert document
// (DOMParser runs no script and loads nothing) and rebuilt from an
// allowlist of elements, keeping only http(s) and mailto links, and the
// images of and links to the copied attachments (/api/attachments/<id>,
// same origin). Given the task's attachments (an ImageSource), it keeps
// instead only the images they serve: those of the attachments the task
// holds and of the uploads they were copied from (/api/uploads/<id>,
// which a description written in the web app and rendered to HTML
// names). The page renders the result as elements, never as markup.

import type { ImageSource } from './descriptionimages';

export type HtmlNode =
	| { type: 'text'; text: string }
	| { type: 'element'; tag: string; href?: string; src?: string; alt?: string; children: HtmlNode[] };

/** The elements kept; any other is replaced by its children (its text stays). */
const KEPT = new Set([
	'p', 'br', 'strong', 'b', 'em', 'i', 'u', 's', 'del', 'code', 'pre', 'blockquote', 'ul', 'ol', 'li',
	'a', 'h1', 'h2', 'h3', 'h4', 'h5', 'h6', 'hr', 'table', 'thead', 'tbody', 'tr', 'th', 'td'
]);

/** The elements dropped with everything inside them. */
const DROPPED = new Set(['script', 'style', 'template', 'iframe', 'object', 'embed', 'noscript', 'svg', 'math']);

/** Headings in a comment sit below the page's: h1 shows as h4. */
const HEADING_OFFSET = 3;
const MAX_HEADING = 6;
const HEADING = /^h([1-6])$/;

/** The deepest nesting kept: deeper content is flattened to its text. */
export const MAX_DEPTH = 32;

const SAFE_URL = /^(?:https?:|mailto:)/i;

/** A copied attachment's address on the app's own origin: the only image source and the only relative link kept. */
const ATTACHMENT_URL = /^\/api\/attachments\/\d+$/;

/** The elements an HTML body opens with: block elements, which the
 * imported editor wrapped every body in (Gordon's HTML notices start with <p>), and
 * the void <br> and <img>, which open no Markdown line. */
const HTML_OPENER = /^<(?:p|div|ul|ol|h[1-6]|blockquote|pre|table|hr|br|img|figure)(?:[\s/>]|$)/i;

/** Whether a body opens with one of HTML_OPENER's elements. Another
 * inline tag or an autolink (<kbd>, <https://x>) can open a Markdown
 * line, so neither counts. */
function startsWithBlockTag(body: string): boolean {
	return HTML_OPENER.test(body.trimStart());
}

/** Whether an entry's body is HTML: imported (source vikunja) comments and descriptions,
 * and the notices Gordon recorded before its notices were Markdown, as
 * long as they open with one of its elements. An imported body without one
 * was written through the API as Markdown (an agent's comment sent
 * without format=markdown), and a refused command's plain sentence
 * Gordon recorded then is text: neither is HTML. */
export function isHtml(entry: { source: string; kind?: string; body: string }): boolean {
	return (
		(entry.source === 'vikunja' || (entry.source === 'gordon' && entry.kind === 'notice')) && startsWithBlockTag(entry.body)
	);
}

/** The kinds of Gordon's entries written in Markdown: the owner's
 * messages, the agents' replies and Gordon's notices (but those isHtml
 * reads as HTML). */
const GORDON_MARKDOWN: ReadonlySet<string> = new Set(['owner_message', 'agent_reply', 'notice']);

/** Whether an entry's body is Markdown: GitHub's, Gordon's own, and
 * an imported one that is not HTML (isHtml). */
export function isMarkdown(entry: { source: string; kind?: string; body: string }): boolean {
	if (isHtml(entry)) return false;
	return (
		entry.source === 'github' ||
		entry.source === 'vikunja' ||
		(entry.source === 'gordon' && GORDON_MARKDOWN.has(entry.kind ?? ''))
	);
}

/** Markdown without its HTML comments (a notice's hidden marker), which
 * a renderer hides. */
export function withoutComments(markdown: string): string {
	return markdown.replace(/<!--[\s\S]*?-->/g, '');
}

/** The safe nodes of an HTML fragment; with images, only an image they
 * answer for (an upload or attachment the task holds) is shown, from
 * where they answer, and any other stays its alt text. */
export function sanitize(html: string, images?: ImageSource): HtmlNode[] {
	const doc = new DOMParser().parseFromString(html, 'text/html');
	return convert(doc.body.childNodes, 0, images);
}

function convert(nodes: NodeListOf<ChildNode>, depth: number, images: ImageSource | undefined): HtmlNode[] {
	const out: HtmlNode[] = [];
	for (const node of nodes) {
		if (node.nodeType === Node.TEXT_NODE) {
			out.push({ type: 'text', text: node.textContent ?? '' });
		} else if (node.nodeType === Node.ELEMENT_NODE) {
			out.push(...element(node as Element, depth, images));
		}
	}
	return out;
}

function element(el: Element, depth: number, images: ImageSource | undefined): HtmlNode[] {
	const tag = el.tagName.toLowerCase();
	if (DROPPED.has(tag)) {
		return [];
	}
	if (depth >= MAX_DEPTH) {
		return [{ type: 'text', text: keptText(el) }];
	}
	const children = convert(el.childNodes, depth + 1, images);
	if (tag === 'img') {
		return image(el, images);
	}
	if (!KEPT.has(tag)) {
		return children;
	}
	const heading = HEADING.exec(tag);
	if (heading) {
		return [{ type: 'element', tag: `h${Math.min(MAX_HEADING, Number(heading[1]) + HEADING_OFFSET)}`, children }];
	}
	if (tag === 'a') {
		const href = el.getAttribute('href')?.trim() ?? '';
		return SAFE_URL.test(href) || ATTACHMENT_URL.test(href) ? [{ type: 'element', tag, href, children }] : children;
	}
	return [{ type: 'element', tag, children }];
}

/** img el as an image: with images, of one they serve (from where they
 * serve it), like a Markdown body's; without, of a copied attachment.
 * Else its alt text in brackets (nothing without one). */
function image(el: Element, images: ImageSource | undefined): HtmlNode[] {
	const alt = el.getAttribute('alt') ?? '';
	const src = el.getAttribute('src')?.trim() ?? '';
	const served = images ? images(src) : ATTACHMENT_URL.test(src) ? src : null;
	if (served !== null) {
		return [{ type: 'element', tag: 'img', src: served, alt, children: [] }];
	}
	return alt ? [{ type: 'text', text: `[${alt}]` }] : [];
}

/** The text under el, less what the dropped elements inside it hold; a walk, so depth costs no stack. */
function keptText(el: Element): string {
	const walker = el.ownerDocument.createTreeWalker(el, NodeFilter.SHOW_ELEMENT | NodeFilter.SHOW_TEXT, (node) =>
		node.nodeType === Node.ELEMENT_NODE && DROPPED.has((node as Element).tagName.toLowerCase())
			? NodeFilter.FILTER_REJECT
			: NodeFilter.FILTER_ACCEPT
	);
	let text = '';
	for (let node = walker.nextNode(); node !== null; node = walker.nextNode()) {
		if (node.nodeType === Node.TEXT_NODE) {
			text += node.textContent ?? '';
		}
	}
	return text;
}
