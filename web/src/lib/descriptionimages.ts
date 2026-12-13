// Images in a Markdown description: a screenshot pasted into the
// description is uploaded and named in the text as an image reference,
// ![name](/api/uploads/<upload id>) in the new-task form (the task, and so
// its attachment, does not exist yet) or ![name](/api/attachments/<id>) in
// the task page's editor (attached at once). The page shows a reference
// as the image when the task holds that attachment, stored; any other
// image stays text. The Markdown parser keeps relative links as text, so
// the references are found in its text nodes.
import type { Block } from '../run/lib/markdown';
import type { Inline } from '../run/lib/inline';
import type { Attachment } from './thread';
import { UPLOAD_PATH } from './uploads';

/** The address an upload is named by: where the web API stored it. */
const UPLOAD_ROUTE = `${UPLOAD_PATH}/`;
/** Where the web API serves an attachment's content (graph.AttachmentURL). */
const ATTACHMENT_ROUTE = '/api/attachments/';

/** An image reference in text: its alt text and the upload or attachment it names. */
const IMAGE_REF = /!\[([^\]\n]*)\]\((\/api\/(?:uploads|attachments)\/\d+)\)/g;

/** Characters a file name loses in an image's alt text: they would end it, or the line. */
const ALT_UNSAFE = /[[\]\\\n\r]/g;

/** The image reference a description names upload id (a file named name) with. */
export function uploadImage(name: string, id: string): string {
	return imageRef(name, UPLOAD_ROUTE + id);
}

/** The image reference a description names attachment id (a file named name) with. */
export function attachmentImage(name: string, id: string): string {
	return imageRef(name, ATTACHMENT_ROUTE + id);
}

function imageRef(name: string, src: string): string {
	return `![${name.replace(ALT_UNSAFE, ' ')}](${src})`;
}

/** text without its image references to upload id, and the blank line each was pasted with. */
export function withoutUpload(text: string, id: string): string {
	const src = UPLOAD_ROUTE + id;
	return text.replace(IMAGE_REF, (ref: string, _alt: string, at: string) => (at === src ? '' : ref)).replace(/\n{3,}/g, '\n\n');
}

/** text with ref inserted at offset, on a paragraph of its own. */
export function insertImage(text: string, offset: number, ref: string): string {
	const at = Math.max(0, Math.min(offset, text.length));
	const before = text.slice(0, at);
	const after = text.slice(at);
	const lead = before === '' ? '' : before.endsWith('\n\n') ? '' : before.endsWith('\n') ? '\n' : '\n\n';
	const trail = after.startsWith('\n\n') ? '' : after.startsWith('\n') ? '\n' : '\n\n';
	return `${before}${lead}${ref}${trail}${after}`;
}

/** Where an image reference's content is served, or null to keep it as text. */
export type ImageSource = (src: string) => string | null;

/** The image sources of a task's attachments: each stored one by its
 * own address, and each copied from an upload by the upload's too. */
export function attachmentSources(attachments: readonly Attachment[]): ImageSource {
	const urls = new Map<string, string>();
	for (const a of attachments) {
		if (a.url === null) {
			continue;
		}
		urls.set(ATTACHMENT_ROUTE + a.id, a.url);
		if (a.uploadId) {
			urls.set(UPLOAD_ROUTE + a.uploadId, a.url);
		}
	}
	return (src) => urls.get(src) ?? null;
}

/** blocks with each image reference source answers made an image. */
export function withImages(blocks: readonly Block[], source: ImageSource): Block[] {
	return blocks.map((b) => blockImages(b, source));
}

function blockImages(block: Block, source: ImageSource): Block {
	const inline = (nodes: readonly Inline[]) => inlineImages(nodes, source);
	switch (block.type) {
		case 'paragraph':
		case 'heading':
			return { ...block, children: inline(block.children) };
		case 'quote':
			return { ...block, children: withImages(block.children, source) };
		case 'list':
			return { ...block, items: block.items.map((item) => withImages(item, source)) };
		case 'table':
			return { ...block, header: block.header.map(inline), rows: block.rows.map((row) => row.map(inline)) };
		default:
			return block;
	}
}

function inlineImages(nodes: readonly Inline[], source: ImageSource): Inline[] {
	return nodes.flatMap((n): Inline[] => {
		switch (n.type) {
			case 'text':
				return textImages(n.text, source);
			case 'strong':
			case 'em':
			case 'del':
			case 'link':
				return [{ ...n, children: inlineImages(n.children, source) }];
			default:
				return [n];
		}
	});
}

/** text split around the image references source serves. */
function textImages(text: string, source: ImageSource): Inline[] {
	const out: Inline[] = [];
	let from = 0;
	for (const m of text.matchAll(IMAGE_REF)) {
		const url = source(m[2] ?? '');
		if (url === null) {
			continue;
		}
		if (m.index > from) {
			out.push({ type: 'text', text: text.slice(from, m.index) });
		}
		out.push({ type: 'image', src: url, alt: m[1] ?? '' });
		from = m.index + m[0].length;
	}
	if (from < text.length) {
		out.push({ type: 'text', text: text.slice(from) });
	}
	return out;
}
