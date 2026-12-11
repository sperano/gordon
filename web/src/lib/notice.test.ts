import { describe, expect, it } from 'vitest';
import { isMarkdownNotice, noticeLines } from './notice';

describe('isMarkdownNotice', () => {
	it("is true only for a Gordon notice that is not HTML", () => {
		expect(isMarkdownNotice({ source: 'gordon', kind: 'notice', body: 'HOLD' })).toBe(true);
		expect(isMarkdownNotice({ source: 'gordon', kind: 'notice', body: '<p>HOLD</p>' })).toBe(false);
		expect(isMarkdownNotice({ source: 'gordon', kind: 'agent_reply', body: 'HOLD' })).toBe(false);
		expect(isMarkdownNotice({ source: 'github', kind: 'notice', body: 'HOLD' })).toBe(false);
	});
});

describe('noticeLines', () => {
	it('drops escapes, emphasis, code marks, link syntax and the hidden marker', () => {
		expect(noticeLines('**A** \\_b\\_ `c` [\\#1](https://x) ~~d~~\n\n<!-- gordon:m -->')).toEqual(['A _b_ c #1 d']);
	});

	it('gives a line per heading, item, quoted paragraph, table row and code line, and none for a rule', () => {
		const md = '# Head\n\n- one\n- two\n\n> quoted\n\n| k | v |\n| - | - |\n| a | `b` |\n\n```\nx\ny\n```\n\n---';
		expect(noticeLines(md)).toEqual(['Head', 'one', 'two', 'quoted', 'k v', 'a b', 'x', 'y']);
	});
});
