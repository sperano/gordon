import { describe, expect, it } from 'vitest';
import { SseParser } from './sse';

describe('SseParser', () => {
	it("reads gqlgen's next and complete events and skips its pings", () => {
		const p = new SseParser();
		expect(p.feed(':\n\nevent: next\ndata: {"a":1}\n\n: ping\n\nevent: complete\n\n')).toEqual([
			{ event: 'next', data: '{"a":1}' },
			{ event: 'complete', data: '' }
		]);
	});

	it('waits for the blank line across chunks', () => {
		const p = new SseParser();
		expect(p.feed('event: ne')).toEqual([]);
		expect(p.feed('xt\ndata: x')).toEqual([]);
		expect(p.feed('y\n')).toEqual([]);
		expect(p.feed('\n')).toEqual([{ event: 'next', data: 'xy' }]);
	});

	it('joins data lines and names an unnamed event message', () => {
		expect(new SseParser().feed('data: a\ndata:b\n\n')).toEqual([{ event: 'message', data: 'a\nb' }]);
	});

	it('reads \\r\\n line ends, split between chunks', () => {
		const p = new SseParser();
		expect(p.feed('event: next\r\ndata: 1\r')).toEqual([]);
		expect(p.feed('\n\r\n')).toEqual([{ event: 'next', data: '1' }]);
	});

	it('reads lone \\r line ends', () => {
		expect(new SseParser().feed('event: next\rdata: 2\r\rx')).toEqual([{ event: 'next', data: '2' }]);
	});

	it('ignores unknown fields and a field without a colon', () => {
		expect(new SseParser().feed('id: 3\nretry: 10\ndata\nevent: next\n\n')).toEqual([{ event: 'next', data: '' }]);
	});
});
