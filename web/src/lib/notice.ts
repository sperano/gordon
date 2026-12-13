// A Gordon Markdown notice as plain text: its escapes, code marks and link
// syntax gone, as an HTML notice is reduced to its text. Branch drafts and
// card excerpts quote a notice this way.
import { parseMarkdown, type Block } from '../run/lib/markdown';
import type { Inline } from '../run/lib/inline';
import { isHtml, withoutComments } from './html';

/** Whether entry is a notice Gordon wrote in Markdown. */
export function isMarkdownNotice(entry: { source: string; kind?: string; body: string }): boolean {
	return entry.source === 'gordon' && entry.kind === 'notice' && !isHtml(entry);
}

/** The text of a Markdown notice, a line per paragraph, heading, item,
 * table row or code line; its HTML comments (the hidden marker) dropped. */
export function noticeLines(markdown: string): string[] {
	return parseMarkdown(withoutComments(markdown)).flatMap(blockLines);
}

function blockLines(block: Block): string[] {
	switch (block.type) {
		case 'paragraph':
		case 'heading':
			return [inlineText(block.children)];
		case 'code':
			return block.text.split('\n');
		case 'quote':
			return block.children.flatMap(blockLines);
		case 'list':
			return block.items.flatMap((item) => item.flatMap(blockLines));
		case 'table':
			return [block.header, ...block.rows].map((row) => row.map(inlineText).join(' '));
		case 'rule':
			return [];
	}
}

function inlineText(nodes: readonly Inline[]): string {
	return nodes
		.map((n) => (n.type === 'text' || n.type === 'code' ? n.text : n.type === 'image' ? n.alt : inlineText(n.children)))
		.join('');
}
