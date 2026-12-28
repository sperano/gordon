// A task's description: an imported HTML one (as the import or
// the task's creation wrote it) or the Markdown of an edit in Gordon. The
// editor writes Markdown, so it opens an HTML description converted to
// Markdown: the text is only ever shown in a textarea and sent back as
// Markdown, never rendered as HTML.
import { graphql, type Fetch } from './api';
import { isHtml } from './html';
import type { TaskStatus } from './thread';

export type DescriptionFormat = 'HTML' | 'MARKDOWN';

/** The API's bound on a description, in bytes. */
export const MAX_DESCRIPTION_BYTES = 16 * 1024;

export const EDIT_DESCRIPTION_MUTATION = `mutation EditDescription($id: ID!, $description: String!) {
  editDescription(id: $id, description: $description) { description descriptionFormat }
}`;

export interface EditedDescription {
	description: string | null;
	descriptionFormat: DescriptionFormat;
}

/** Writes the description editor's Markdown. */
export interface DescriptionsApi {
	edit: (id: string, description: string) => Promise<EditedDescription>;
}

export function descriptionsApi(fetchFn: Fetch): DescriptionsApi {
	return {
		edit: async (id, description) =>
			(await graphql<{ editDescription: EditedDescription }>(fetchFn, EDIT_DESCRIPTION_MUTATION, { id, description }))
				.editDescription
	};
}

/**
 * Whether a task without a description is offered one: only before its work
 * started, an idle (backlog) task never planned. Once a plan was asked for
 * (planned) or the task left the backlog (queued, run, finished), its
 * description is the plan's or the run's input already given, so the page
 * offers no "Add a description"; an existing description stays editable.
 */
export function descriptionAddable(status: TaskStatus, planned: boolean): boolean {
	return status === 'BACKLOG' && !planned;
}

/** The text the editor opens with: Markdown (Gordon's, or an imported body holding no HTML) as it is, an HTML description converted, none empty. */
export function editableText(description: string | null, format: DescriptionFormat): string {
	if (description === null) {
		return '';
	}
	return format === 'MARKDOWN' || !isHtml({ source: 'vikunja', body: description }) ? description : htmlToMarkdown(description);
}

/** The elements dropped with everything inside them. */
const DROPPED = new Set(['script', 'style', 'template', 'iframe', 'object', 'embed', 'noscript', 'svg', 'math']);

const HEADING = /^h([1-6])$/;

/** The characters of text that inline Markdown would read as syntax. */
const INLINE_SYNTAX = /[\\`*_[\]<~&]/g;

/** The line starts that block Markdown would read as a heading, a setext underline, quote, list item or rule; the marker ($2) is escaped. */
const BLOCK_MARKER = /^(\s*)(#{1,6}(?=\s|$)|=(?==*[ \t]*$)|>|[-+](?=\s|$|[-+]))/gm;
const ORDERED_MARKER = /^(\s*\d{1,9})([.)])(?=\s|$)/gm;

/** An ol's start attribute, as the Markdown renderer bounds it. */
const LIST_START = /^\d{1,9}$/;

/** Markdown of an HTML fragment: its blocks separated by a blank line, inline formatting kept, any other element's text. */
export function htmlToMarkdown(html: string): string {
	const doc = new DOMParser().parseFromString(html, 'text/html');
	return blocks(doc.body.childNodes).trim();
}

/** Text with what Markdown would read as inline syntax escaped. */
function escapeInline(text: string): string {
	return text.replace(INLINE_SYNTAX, '\\$&');
}

/** A paragraph's lines with a leading block marker escaped, and runs of blank lines (from br) made one. */
function prose(text: string): string {
	return text
		.replace(/\n{3,}/g, '\n\n')
		.replace(BLOCK_MARKER, '$1\\$2')
		.replace(ORDERED_MARKER, '$1\\$2');
}

/** The Markdown of nodes, block elements on lines of their own. */
function blocks(nodes: NodeListOf<ChildNode>): string {
	let out = '';
	let inline = '';
	const flush = () => {
		const text = prose(inline.trim());
		if (text !== '') {
			out += text + '\n\n';
		}
		inline = '';
	};
	for (const node of nodes) {
		if (node.nodeType === Node.ELEMENT_NODE && DROPPED.has((node as Element).tagName.toLowerCase())) {
			continue;
		}
		const block = node.nodeType === Node.ELEMENT_NODE ? blockOf(node as Element) : undefined;
		if (block === undefined) {
			inline += inlineOf(node);
			continue;
		}
		flush();
		if (block !== '') {
			out += block + '\n\n';
		}
	}
	flush();
	return out;
}

/** The Markdown of a block element; undefined for an inline one. */
function blockOf(el: Element): string | undefined {
	const tag = el.tagName.toLowerCase();
	const heading = HEADING.exec(tag);
	switch (true) {
		case DROPPED.has(tag):
			return '';
		case heading !== null:
			return '#'.repeat(Number(heading[1])) + ' ' + inlineText(el);
		case tag === 'p' || tag === 'div':
			return blocks(el.childNodes).trim();
		case tag === 'pre':
			return '```\n' + (el.textContent ?? '').replace(/\n$/, '') + '\n```';
		case tag === 'blockquote':
			return prefixed(blocks(el.childNodes).trim(), '> ');
		case tag === 'ul' || tag === 'ol':
			return list(el, tag === 'ol');
		case tag === 'hr':
			return '---';
		case tag === 'table':
			return table(el);
	}
	return undefined;
}

/** Every line of text after prefix (a blank line keeps the prefix without its trailing space). */
function prefixed(text: string, prefix: string): string {
	return text
		.split('\n')
		.map((line) => (line === '' ? prefix.trimEnd() : prefix + line))
		.join('\n');
}

/** A list's items, each on its marker (an ol's numbered from its start), what follows its first line indented under it. */
function list(el: Element, ordered: boolean): string {
	const start = el.getAttribute('start')?.trim() ?? '';
	const first = LIST_START.test(start) ? Number(start) : 1;
	const items: string[] = [];
	for (const child of el.children) {
		if (child.tagName.toLowerCase() !== 'li') {
			continue;
		}
		const marker = ordered ? `${first + items.length}. ` : '- ';
		const [head, ...rest] = blocks(child.childNodes).trim().split('\n');
		const indent = ' '.repeat(marker.length);
		items.push([marker + (head ?? ''), ...rest.map((line) => (line === '' ? '' : indent + line))].join('\n'));
	}
	return items.join('\n');
}

/** A table's rows as a pipe table, its first row the header. */
function table(el: Element): string {
	const rows = [...el.querySelectorAll('tr')].map((tr) =>
		[...tr.children].map((cell) => inlineText(cell).replaceAll('|', '\\|'))
	);
	if (rows.length === 0) {
		return '';
	}
	const line = (cells: string[]) => '| ' + cells.join(' | ') + ' |';
	const [head, ...body] = rows;
	return [line(head), line(head.map(() => '---')), ...body.map(line)].join('\n');
}

/** An element's inline Markdown on one line. */
function inlineText(el: Element): string {
	return [...el.childNodes].map(inlineOf).join('').trim();
}

/** The Markdown of an inline node: its text with its whitespace collapsed and its syntax escaped, and its formatting. */
function inlineOf(node: ChildNode): string {
	if (node.nodeType === Node.TEXT_NODE) {
		return escapeInline((node.textContent ?? '').replace(/\s+/g, ' '));
	}
	if (node.nodeType !== Node.ELEMENT_NODE) {
		return '';
	}
	const el = node as Element;
	const tag = el.tagName.toLowerCase();
	const inner = () => [...el.childNodes].map(inlineOf).join('');
	switch (tag) {
		case 'br':
			return '\n';
		case 'strong':
		case 'b':
			return wrap(inner(), '**');
		case 'em':
		case 'i':
			return wrap(inner(), '*');
		case 's':
		case 'del':
			return wrap(inner(), '~~');
		case 'code':
			return '`' + (el.textContent ?? '') + '`';
		case 'a': {
			const href = el.getAttribute('href');
			return href ? `[${inner()}](${href})` : inner();
		}
		case 'img': {
			const src = el.getAttribute('src');
			return src ? `![${escapeInline(el.getAttribute('alt') ?? '')}](${src})` : '';
		}
	}
	if (DROPPED.has(tag)) {
		return '';
	}
	const block = blockOf(el);
	return block === undefined ? inner() : block;
}

/** text between marker, its surrounding spaces outside them; whitespace-only text as it is, without the marker. */
function wrap(text: string, marker: string): string {
	const trimmed = text.trim();
	if (trimmed === '') {
		return text;
	}
	const lead = text.startsWith(' ') ? ' ' : '';
	const trail = text.endsWith(' ') ? ' ' : '';
	return lead + marker + trimmed + marker + trail;
}
