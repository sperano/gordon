import { describe, expect, it } from 'vitest';
import type { Fetch } from './api';
import { parseMarkdown } from '../run/lib/markdown';
import { descriptionEditable, descriptionsApi, EDIT_DESCRIPTION_MUTATION, editableText, htmlToMarkdown } from './description';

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
		['an ordered list from its start', '<ol start="5"><li>fifth</li><li>sixth</li></ol>', '5. fifth\n6. sixth'],
		['an ordered list with a bad start from 1', '<ol start="x"><li>first</li></ol>', '1. first'],
		['an ordered list with a negative start from 1', '<ol start="-3"><li>first</li></ol>', '1. first'],
		['an ordered list with a ten-digit start from 1', '<ol start="1234567890"><li>first</li></ol>', '1. first'],
		['an ordered list with a nine-digit start keeps it', '<ol start="123456789"><li>n</li></ol>', '123456789. n'],
		['image alt syntax is escaped', '<p><img src="/a" alt="a_b*"></p>', '![a\\_b\\*](/a)'],
		['an ampersand is escaped', '<p>&amp;amp; and a &amp; b</p>', '\\&amp; and a \\& b'],
		['a line of equals signs is escaped', '<p>Title<br>===</p><p>a == b</p>', 'Title\n\\===\n\na == b'],
		['a code block keeps its blank lines', '<pre>a\n\n\n\nb</pre>', '```\na\n\n\n\nb\n```'],
		['line breaks make one blank line at most', '<p>a<br><br><br><br>b</p>', 'a\n\nb'],
		['inline syntax in text is escaped', '<p>Use *args*, _x_, `y`, [z], ~~w~~, &lt;b&gt; and a\\b</p>',
			'Use \\*args\\*, \\_x\\_, \\`y\\`, \\[z\\], \\~\\~w\\~\\~, \\<b> and a\\\\b'],
		['block markers starting a line are escaped', '<p># no</p><p>- no</p><p>+ no</p><p>&gt; no</p><p>5. no</p><p>2) no</p><p>---</p>',
			'\\# no\n\n\\- no\n\n\\+ no\n\n\\> no\n\n5\\. no\n\n2\\) no\n\n\\---'],
		['markers inside a line, or not followed by space, stay as they are', '<p>a - b # c</p><p>-5 and 3.14</p>', 'a - b # c\n\n-5 and 3.14'],
		['an empty description', '', '']
	])('%s', (_name, html, markdown) => {
		expect(htmlToMarkdown(html)).toBe(markdown);
	});
});

describe('htmlToMarkdown and the renderer', () => {
	it('renders converted text as the HTML showed it', () => {
		const md = htmlToMarkdown(
			'<p>Use *args* and 2 * 3</p><p># not a heading</p><ol start="5"><li>five</li></ol>'
		);
		expect(parseMarkdown(md)).toEqual([
			{ type: 'paragraph', children: [{ type: 'text', text: 'Use *args* and 2 * 3' }] },
			{ type: 'paragraph', children: [{ type: 'text', text: '# not a heading' }] },
			{ type: 'list', ordered: true, start: 5, items: [[{ type: 'paragraph', children: [{ type: 'text', text: 'five' }] }]] }
		]);
	});
});

describe('editableText', () => {
	it('opens Markdown as it is, HTML converted and no description empty', () => {
		expect(editableText('Do *it* <b>raw</b>', 'MARKDOWN')).toBe('Do *it* <b>raw</b>');
		expect(editableText('<p>Do <em>it</em></p>', 'HTML')).toBe('Do *it*');
		// A Vikunja body holding no HTML was written as Markdown: it opens as it is.
		expect(editableText('## Plan\n\n- a_b', 'HTML')).toBe('## Plan\n\n- a_b');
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

describe('descriptionEditable', () => {
	it('allows an idle task never planned', () => {
		expect(descriptionEditable('BACKLOG', false)).toBe(true);
	});

	it('refuses a planned task', () => {
		expect(descriptionEditable('BACKLOG', true)).toBe(false);
	});

	it.each(['QUEUED', 'RUNNING', 'WAITING_ON_YOU', 'REVIEW', 'READY_TO_MERGE', 'DONE', 'WONT_DO'] as const)(
		'refuses a task out of the backlog (%s)',
		(status) => {
			expect(descriptionEditable(status, false)).toBe(false);
		}
	);
});
