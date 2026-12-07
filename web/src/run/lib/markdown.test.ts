import { describe, expect, it } from 'vitest';
import { MAX_BLOCK_DEPTH, parseMarkdown, type Block } from './markdown';

const text = (t: string) => ({ type: 'text', text: t }) as const;

function depthOf(blocks: readonly Block[]): number {
  return Math.max(
    0,
    ...blocks.map((b) => {
      if (b.type === 'quote') return 1 + depthOf(b.children);
      if (b.type === 'list') return 1 + Math.max(0, ...b.items.map(depthOf));
      return 0;
    }),
  );
}

describe('parseMarkdown', () => {
  it('splits paragraphs on blank lines and keeps their line breaks', () => {
    expect(parseMarkdown('one\ntwo\n\nthree')).toEqual([
      { type: 'paragraph', children: [text('one\ntwo')] },
      { type: 'paragraph', children: [text('three')] },
    ]);
  });

  it('parses ATX headings and strips closing hashes', () => {
    expect(parseMarkdown('# Title\n### Sub ##\n#nospace\n####### seven')).toEqual([
      { type: 'heading', level: 1, children: [text('Title')] },
      { type: 'heading', level: 3, children: [text('Sub')] },
      { type: 'paragraph', children: [text('#nospace\n####### seven')] },
    ]);
  });

  it('parses fenced code verbatim, markup and HTML included', () => {
    const code = '<script>alert(1)</script>\n**not bold**\n\n  indented';
    expect(parseMarkdown('```go extra\n' + code + '\n```\nafter')).toEqual([
      { type: 'code', info: 'go', text: code },
      { type: 'paragraph', children: [text('after')] },
    ]);
    expect(parseMarkdown('~~~\nunclosed\n```')).toEqual([
      { type: 'code', info: '', text: 'unclosed\n```' },
    ]);
  });

  it('parses lists, nested and ordered, interrupting a paragraph', () => {
    expect(parseMarkdown('Summary:\n- one\n  - nested\n- two\n\n3. three\n4. four')).toEqual([
      { type: 'paragraph', children: [text('Summary:')] },
      {
        type: 'list',
        ordered: false,
        start: 1,
        items: [
          [
            { type: 'paragraph', children: [text('one')] },
            {
              type: 'list',
              ordered: false,
              start: 1,
              items: [[{ type: 'paragraph', children: [text('nested')] }]],
            },
          ],
          [{ type: 'paragraph', children: [text('two')] }],
        ],
      },
      {
        type: 'list',
        ordered: true,
        start: 3,
        items: [
          [{ type: 'paragraph', children: [text('three')] }],
          [{ type: 'paragraph', children: [text('four')] }],
        ],
      },
    ]);
  });

  it('parses block quotes and rules', () => {
    expect(parseMarkdown('> quoted\n> more\n\n---')).toEqual([
      { type: 'quote', children: [{ type: 'paragraph', children: [text('quoted\nmore')] }] },
      { type: 'rule' },
    ]);
  });

  it('parses GFM tables, escaped pipes included', () => {
    expect(parseMarkdown('| File | Change |\n| --- | :-: |\n| `a.go` | a \\| b |')).toEqual([
      {
        type: 'table',
        header: [[text('File')], [text('Change')]],
        rows: [[[{ type: 'code', text: 'a.go' }], [text('a | b')]]],
      },
    ]);
  });

  it('needs as many delimiter cells as header cells for a table', () => {
    expect(parseMarkdown('a | b\n---')).toEqual([
      { type: 'paragraph', children: [text('a | b')] },
      { type: 'rule' },
    ]);
    expect(parseMarkdown('a | b\n|---|---|---|')).toEqual([
      { type: 'paragraph', children: [text('a | b\n|---|---|---|')] },
    ]);
  });

  it('keeps raw HTML as paragraph text', () => {
    const html = '<div onclick="alert(1)">\n<iframe src="/x"></iframe>';
    expect(parseMarkdown(html)).toEqual([{ type: 'paragraph', children: [text(html)] }]);
  });

  it('stops nesting at MAX_BLOCK_DEPTH', () => {
    const blocks = parseMarkdown('> '.repeat(MAX_BLOCK_DEPTH + 3) + 'deep');
    expect(depthOf(blocks)).toBe(MAX_BLOCK_DEPTH);
    expect(depthOf(parseMarkdown('- '.repeat(MAX_BLOCK_DEPTH + 3) + 'deep'))).toBe(MAX_BLOCK_DEPTH);
  });

  // Each input would stall a parser that rescans lines; at 64 KiB this one
  // parses them within the test's timeout. The assertions check the result.
  const SIZE = 65536;
  const lines = (line: string, n: number) => Array.from({ length: n }, () => line).join('\n');
  it('caps 64 KiB of nested quotes and list markers at MAX_BLOCK_DEPTH', () => {
    expect(depthOf(parseMarkdown('> '.repeat(SIZE / 2) + 'x'))).toBe(MAX_BLOCK_DEPTH);
    expect(depthOf(parseMarkdown('- '.repeat(SIZE / 2) + 'x'))).toBe(MAX_BLOCK_DEPTH);
  });

  it.each([
    [
      'quote lines',
      '> a\n'.repeat(SIZE / 4),
      [{ type: 'quote', children: [{ type: 'paragraph', children: [text(lines('a', SIZE / 4))] }] }],
    ],
    [
      'list lines',
      '- a\n  b\n'.repeat(SIZE / 8),
      [
        {
          type: 'list',
          ordered: false,
          start: 1,
          items: Array.from({ length: SIZE / 8 }, () => [{ type: 'paragraph', children: [text('a\nb')] }]),
        },
      ],
    ],
    [
      'table rows',
      '| a | b |\n|---|---|\n' + '| a | b |\n'.repeat(SIZE / 10),
      [
        {
          type: 'table',
          header: [[text('a')], [text('b')]],
          rows: Array.from({ length: SIZE / 10 }, () => [[text('a')], [text('b')]]),
        },
      ],
    ],
    ['fences', '```\n'.repeat(SIZE / 4), Array.from({ length: SIZE / 8 }, () => ({ type: 'code', info: '', text: '' }))],
    ['headings', '#'.repeat(SIZE), [{ type: 'paragraph', children: [text('#'.repeat(SIZE))] }]],
    ['heading spaces', '# ' + ' '.repeat(SIZE) + '#', [{ type: 'heading', level: 1, children: [] }]],
    ['blank lines', '\n'.repeat(SIZE), []],
    ['emphasis in lines', '*a \n'.repeat(SIZE / 4), [{ type: 'paragraph', children: [text(lines('*a', SIZE / 4))] }]],
  ])('parses 64 KiB of %s', (_name, input, blocks) => {
    expect(parseMarkdown(input)).toEqual(blocks);
  });
});
