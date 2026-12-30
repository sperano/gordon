import { describe, expect, it } from 'vitest';
import { isHtml, isMarkdown, MAX_DEPTH, sanitize, withoutComments, type HtmlNode } from './html';

const text = (t: string): HtmlNode => ({ type: 'text', text: t });

describe('sanitize', () => {
	it('keeps the allowed elements and their text', () => {
		expect(sanitize('<p>go <strong>now</strong><br>ok</p>')).toEqual([
			{
				type: 'element',
				tag: 'p',
				children: [text('go '), { type: 'element', tag: 'strong', children: [text('now')] }, { type: 'element', tag: 'br', children: [] }, text('ok')]
			}
		]);
	});

	it('drops scripts and styles with their content, and unwraps other elements', () => {
		expect(sanitize('<script>alert(1)</script><style>p{}</style><span class="x" onclick="evil()">kept</span>')).toEqual([
			text('kept')
		]);
	});

	it('drops every embedding element with its content', () => {
		expect(
			sanitize(
				'<iframe>a</iframe><svg onload="f()"><text>b</text></svg><object>c</object><embed>' +
					'<template>d</template><noscript>e</noscript><math><mi>f</mi></math>kept'
			)
		).toEqual([text('kept')]);
	});

	it('leaves dropped elements out of the text it flattens past the bound', () => {
		const open = '<blockquote>'.repeat(MAX_DEPTH);
		const close = '</blockquote>'.repeat(MAX_DEPTH);
		const html = `${open}<span>a<b><script>s()</script><svg><text>v</text></svg>b</b><style>x</style>c</span>${close}`;
		let node = sanitize(html)[0];
		while (node.type === 'element') {
			node = node.children[0];
		}
		expect(node).toEqual(text('abc'));
	});

	it('keeps only http, https and mailto links', () => {
		expect(sanitize('<a href="https://example.com/x">a</a><a href="javascript:alert(1)">b</a><a href=" mailto:e@x ">c</a><a>d</a>')).toEqual([
			{ type: 'element', tag: 'a', href: 'https://example.com/x', children: [text('a')] },
			text('b'),
			{ type: 'element', tag: 'a', href: 'mailto:e@x', children: [text('c')] },
			text('d')
		]);
	});

	it('shows an image as its alt text, or not at all', () => {
		expect(sanitize('<img src="https://x/a.png" alt="graph"><img src="https://x/b.png">')).toEqual([text('[graph]')]);
	});

	it('moves headings below the page headings', () => {
		expect(sanitize('<h1>a</h1><h3>b</h3>').map((n) => (n.type === 'element' ? n.tag : ''))).toEqual(['h4', 'h6']);
	});

	it('keeps an image of a copied attachment, and a link to one', () => {
		expect(sanitize('<p><img src="/api/attachments/12" alt="shot" onerror="x()"></p>')).toEqual([
			{ type: 'element', tag: 'p', children: [{ type: 'element', tag: 'img', src: '/api/attachments/12', alt: 'shot', children: [] }] }
		]);
		expect(sanitize('<a href="/api/attachments/7">f</a>')).toEqual([
			{ type: 'element', tag: 'a', href: '/api/attachments/7', children: [text('f')] }
		]);
	});

	it('shows an image the task\'s attachments serve from where they serve it', () => {
		const served: Record<string, string> = { '/api/uploads/78': '/api/attachments/178', '/api/attachments/12': '/files/12' };
		const images = (src: string) => served[src] ?? null;
		expect(sanitize('<p><img src=" /api/uploads/78 " alt="image.png"></p>', images)).toEqual([
			{ type: 'element', tag: 'p', children: [{ type: 'element', tag: 'img', src: '/api/attachments/178', alt: 'image.png', children: [] }] }
		]);
		expect(sanitize('<img src="/api/uploads/79" alt="gone">', images)).toEqual([text('[gone]')]);
		expect(sanitize('<img src="/api/attachments/12" alt="shot">', images)).toEqual([
			{ type: 'element', tag: 'img', src: '/files/12', alt: 'shot', children: [] }
		]);
	});

	it('shows an attachment the task\'s attachments do not serve as its alt text, like a Markdown body', () => {
		const images = () => null;
		expect(sanitize('<img src="/api/attachments/13" alt="gone">', images)).toEqual([text('[gone]')]);
		expect(sanitize('<img src="/api/attachments/13">', images)).toEqual([]);
	});

	it('shows an upload\'s image as its alt text without the task\'s attachments', () => {
		expect(sanitize('<img src="/api/uploads/78" alt="image.png">')).toEqual([text('[image.png]')]);
	});

	it('keeps an attachment image or link whose URL has surrounding whitespace, trimmed', () => {
		expect(sanitize('<img src=" /api/attachments/12\n" alt="shot">')).toEqual([
			{ type: 'element', tag: 'img', src: '/api/attachments/12', alt: 'shot', children: [] }
		]);
		expect(sanitize('<a href=" /api/attachments/7 ">f</a>')).toEqual([
			{ type: 'element', tag: 'a', href: '/api/attachments/7', children: [text('f')] }
		]);
	});

	it.each([
		'https://evil.example/a.png',
		'javascript:alert(1)',
		'data:image/png;base64,AAAA',
		'/api/attachments/1/../x',
		'/api/attachments/1/',
		'/api/attachments/1?x=1',
		'/api/attachments/abc',
		'//evil/api/attachments/1',
		'/api/attachments/1\n2'
	])('drops an image from %s (its alt stays as text) and a link to it', (src) => {
		expect(sanitize(`<img src="${src}" alt="a">`)).toEqual([text('[a]')]);
		expect(sanitize(`<img src="${src}">`)).toEqual([]);
		if (!src.startsWith('http')) {
			expect(sanitize(`<a href="${src}">l</a>`)).toEqual([text('l')]);
		}
	});

	it('flattens what is nested deeper than the bound to its text', () => {
		const html = '<blockquote>'.repeat(MAX_DEPTH + 2) + 'deep' + '</blockquote>'.repeat(MAX_DEPTH + 2);
		let node = sanitize(html)[0];
		let depth = 0;
		while (node.type === 'element') {
			node = node.children[0];
			depth++;
		}
		expect(depth).toBe(MAX_DEPTH);
		expect(node).toEqual(text('deep'));
	});
});

describe('isHtml', () => {
	it("reads Vikunja's bodies and Gordon's notices that open with a block element as HTML, nothing else", () => {
		expect(isHtml({ source: 'vikunja', kind: 'comment', body: '<p>x</p>' })).toBe(true);
		expect(isHtml({ source: 'vikunja', body: '\n  <p>x</p>' })).toBe(true);
		expect(isHtml({ source: 'vikunja', kind: 'comment', body: '**Done**: <b>x</b>' })).toBe(false);
		expect(isHtml({ source: 'vikunja', body: '' })).toBe(false);
		expect(isHtml({ source: 'vikunja', body: '<ul><li>x</li></ul>' })).toBe(true);
		expect(isHtml({ source: 'vikunja', body: '<H2 id="a">x</H2>' })).toBe(true);
		expect(isHtml({ source: 'vikunja', body: '<hr/>' })).toBe(true);
		expect(isHtml({ source: 'vikunja', body: '<https://example.com> is the link' })).toBe(false);
		expect(isHtml({ source: 'vikunja', body: '<kbd>x</kbd> then **bold**' })).toBe(false);
		expect(isHtml({ source: 'vikunja', body: '<pre-commit> hook' })).toBe(false);
		expect(isHtml({ source: 'gordon', kind: 'notice', body: '<p>OLD</p>' })).toBe(true);
		expect(isHtml({ source: 'gordon', kind: 'notice', body: ' <p>OLD</p>' })).toBe(true);
		expect(isHtml({ source: 'gordon', kind: 'notice', body: 'NEW `x` <b>' })).toBe(false);
		expect(isHtml({ source: 'gordon', kind: 'agent_reply', body: '<p>x</p>' })).toBe(false);
		expect(isHtml({ source: 'gordon', kind: 'owner_message', body: '<p>x</p>' })).toBe(false);
		expect(isHtml({ source: 'gordon', body: '<p>x</p>' })).toBe(false);
		expect(isHtml({ source: 'github', kind: 'notice', body: '<p>x</p>' })).toBe(false);
	});

	it.each([
		'<p>x</p>', '<div>x</div>', '<ul><li>x</li></ul>', '<ol><li>x</li></ol>', '<h1>x</h1>', '<h3>x</h3>', '<h6>x</h6>',
		'<blockquote>x</blockquote>', '<pre>x</pre>', '<table><tr><td>x</td></tr></table>', '<hr>', '<br>', '<br/>',
		'<img src="/api/attachments/1">', '<figure>x</figure>', '<P>x</P>'
	])('reads a Vikunja body opening with %s as HTML', (body) => {
		expect(isHtml({ source: 'vikunja', body })).toBe(true);
	});

	it.each(['<h7>x</h7>', '<pa>x</pa>', '<span>x</span>', '<divx>', '<imgx>', '<tablet>'])(
		'reads a Vikunja body opening with %s as Markdown',
		(body) => {
			expect(isHtml({ source: 'vikunja', body })).toBe(false);
		}
	);
});

describe('isMarkdown', () => {
	it("reads GitHub's entries, Gordon's messages and Markdown notices and Vikunja's non-HTML bodies as Markdown", () => {
		expect(isMarkdown({ source: 'github', kind: 'comment', body: 'x' })).toBe(true);
		expect(isMarkdown({ source: 'gordon', kind: 'notice', body: 'NEW `x`' })).toBe(true);
		expect(isMarkdown({ source: 'gordon', kind: 'agent_reply', body: 'x' })).toBe(true);
		expect(isMarkdown({ source: 'gordon', kind: 'owner_message', body: 'x' })).toBe(true);
		expect(isMarkdown({ source: 'gordon', kind: 'notice', body: '<p>OLD</p>' })).toBe(false);
		expect(isMarkdown({ source: 'gordon', kind: 'step', body: 'just dns' })).toBe(false);
		expect(isMarkdown({ source: 'vikunja', kind: 'comment', body: '- x' })).toBe(true);
		expect(isMarkdown({ source: 'vikunja', kind: 'comment', body: '<p>x</p>' })).toBe(false);
		expect(isMarkdown({ source: 'vikunja', kind: 'comment', body: '<kbd>x</kbd> then **bold**' })).toBe(true);
	});
});

describe('withoutComments', () => {
	it('drops every HTML comment, a multi-line one included', () => {
		expect(withoutComments('MERGED.\n\n<!-- gordon:merge-steps entry=5 -->')).toBe('MERGED.\n\n');
		expect(withoutComments('a<!-- x\ny -->b<!-- z -->c')).toBe('abc');
		expect(withoutComments('no comment')).toBe('no comment');
	});
});
