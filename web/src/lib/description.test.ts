import { describe, expect, it } from 'vitest';
import type { Fetch } from './api';
import { descriptionsApi, EDIT_DESCRIPTION_MUTATION, editableText, htmlToMarkdown } from './description';

describe('htmlToMarkdown', () => {
	it.each([
		['paragraphs', '<p>One</p>\n<p>Two</p>', 'One\n\nTwo'],
		['inline formatting', '<p>a <strong>bold</strong> <em>word</em>, <s>gone</s> and <code>x&lt;y</code></p>',
			'a **bold** *word*, ~~gone~~ and `x<y`'],
		['a link and an image', '<p><a href="https://x.example/a">the doc</a> <img src="/api/attachments/3" alt="shot"></p>',
			'[the doc](https://x.example/a) ![shot](/api/attachments/3)'],
		['headings keep their level', '<h1>Top</h1><h3>Third</h3>', '# Top\n\n### Third'],
		['a list with a nested list', '<ul><li><p>one</p></li><li>two<ul><li>deep</li></ul></li></ul>', '- one\n- two\n\n  - deep'],
		['an ordered list', '<ol><li>first</li><li>second</li></ol>', '1. first\n2. second'],
		['a code block', '<pre><code>go test ./...\nok\n</code></pre>', '```\ngo test ./...\nok\n```'],
		['a quote', '<blockquote><p>said</p><p>twice</p></blockquote>', '> said\n>\n> twice'],
		['a rule', '<p>a</p><hr><p>b</p>', 'a\n\n---\n\nb'],
		['a table', '<table><tr><th>k</th><th>v</th></tr><tr><td>a|b</td><td>1</td></tr></table>',
			'| k | v |\n| --- | --- |\n| a\\|b | 1 |'],
		['scripts are dropped, unknown elements keep their text', '<p>x<script>alert(1)</script><span>y</span></p>', 'xy'],
		['text outside a paragraph', 'plain <b>text</b>', 'plain **text**'],
		['a line break', '<p>a<br>b</p>', 'a\nb'],
		['an empty description', '', '']
	])('%s', (_name, html, markdown) => {
		expect(htmlToMarkdown(html)).toBe(markdown);
	});
});

describe('editableText', () => {
	it('opens Markdown as it is, HTML converted and no description empty', () => {
		expect(editableText('Do *it* <b>raw</b>', 'MARKDOWN')).toBe('Do *it* <b>raw</b>');
		expect(editableText('<p>Do <em>it</em></p>', 'HTML')).toBe('Do *it*');
		expect(editableText(null, 'HTML')).toBe('');
	});
});

describe('descriptionsApi', () => {
	it('sends the edit and answers what the API stored', async () => {
		const bodies: { query: string; variables: Record<string, unknown> }[] = [];
		const fetchFn: Fetch = async (_input, init) => {
			bodies.push(JSON.parse(init.body as string));
			return new Response(JSON.stringify({ data: { editDescription: { description: 'new', descriptionFormat: 'MARKDOWN' } } }), {
				status: 200
			});
		};
		expect(await descriptionsApi(fetchFn).edit('7', 'new')).toEqual({ description: 'new', descriptionFormat: 'MARKDOWN' });
		expect(bodies).toEqual([{ query: EDIT_DESCRIPTION_MUTATION, variables: { id: '7', description: 'new' } }]);
	});
});
