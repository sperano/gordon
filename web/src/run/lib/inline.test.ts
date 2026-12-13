import { describe, expect, it } from 'vitest';
import { MAX_DESTINATION_SCAN, MAX_INLINE_DEPTH, parseInline, type Inline } from './inline';

// The literal text a tree renders, as a reader sees it.
function textOf(nodes: readonly Inline[]): string {
  return nodes
    .map((n) => ('children' in n ? textOf(n.children) : n.type === 'image' ? n.alt : n.text))
    .join('');
}

function depthOf(nodes: readonly Inline[]): number {
  return Math.max(0, ...nodes.map((n) => ('children' in n ? 1 + depthOf(n.children) : 0)));
}

describe('parseInline', () => {
  it('keeps plain text, HTML included, as text', () => {
    const html = 'see <img src=x onerror=alert(1)> and <script>alert(1)</script>';
    expect(parseInline(html)).toEqual([{ type: 'text', text: html }]);
  });

  it('parses code spans, emphasis and strikethrough', () => {
    expect(parseInline('run `go test` **now**, *please* ~~not~~')).toEqual([
      { type: 'text', text: 'run ' },
      { type: 'code', text: 'go test' },
      { type: 'text', text: ' ' },
      { type: 'strong', children: [{ type: 'text', text: 'now' }] },
      { type: 'text', text: ', ' },
      { type: 'em', children: [{ type: 'text', text: 'please' }] },
      { type: 'text', text: ' ' },
      { type: 'del', children: [{ type: 'text', text: 'not' }] },
    ]);
  });

  it('keeps markup inside code spans literal', () => {
    expect(parseInline('`` a ` **b** `` c')).toEqual([
      { type: 'code', text: 'a ` **b**' },
      { type: 'text', text: ' c' },
    ]);
  });

  it('leaves snake_case, spaced asterisks and unmatched delimiters alone', () => {
    for (const text of ['a_b_c', '2 * 3 * 4', '**open', '`open', 'a ~~ b', '[x](', '<a']) {
      expect(textOf(parseInline(text)), text).toBe(text);
      expect(parseInline(text).every((n) => n.type === 'text')).toBe(true);
    }
  });

  it('honours backslash escapes', () => {
    expect(parseInline('\\*not em\\*')).toEqual([{ type: 'text', text: '*not em*' }]);
  });

  it('links safe URLs only', () => {
    expect(parseInline('[the PR](https://github.com/example/widget/pull/7)')).toEqual([
      {
        type: 'link',
        href: 'https://github.com/example/widget/pull/7',
        children: [{ type: 'text', text: 'the PR' }],
      },
    ]);
    const unsafe = '[click](javascript:alert(1))';
    expect(parseInline(unsafe).some((n) => n.type === 'link')).toBe(false);
    expect(textOf(parseInline(unsafe))).toBe(unsafe);
    expect(parseInline('<javascript:alert(1)>').some((n) => n.type === 'link')).toBe(false);
  });

  it('keeps balanced parentheses inside a link destination', () => {
    expect(parseInline('[a](https://example.com/(foo)) b')).toEqual([
      { type: 'link', href: 'https://example.com/(foo)', children: [{ type: 'text', text: 'a' }] },
      { type: 'text', text: ' b' },
    ]);
  });

  it('ends an unbalanced link destination at its first closing parenthesis', () => {
    expect(parseInline('[a](https://example.com/x)(y')).toEqual([
      { type: 'link', href: 'https://example.com/x', children: [{ type: 'text', text: 'a' }] },
      { type: 'text', text: '(y' },
    ]);
    const far = '[a](https://example.com/(' + 'b'.repeat(MAX_DESTINATION_SCAN) + '))';
    expect(parseInline(far)).toEqual([
      {
        type: 'link',
        href: 'https://example.com/(' + 'b'.repeat(MAX_DESTINATION_SCAN),
        children: [{ type: 'text', text: 'a' }],
      },
      { type: 'text', text: ')' },
    ]);
  });

  it('links autolinks and bare URLs without trailing punctuation', () => {
    expect(parseInline('<https://example.com/a>')).toEqual([
      {
        type: 'link',
        href: 'https://example.com/a',
        children: [{ type: 'text', text: 'https://example.com/a' }],
      },
    ]);
    const nodes = parseInline('See https://example.com/a_(b), then (https://example.com/c).');
    const links = nodes.filter((n) => n.type === 'link').map((n) => n.href);
    expect(links).toEqual(['https://example.com/a_(b)', 'https://example.com/c']);
    expect(textOf(nodes)).toBe('See https://example.com/a_(b), then (https://example.com/c).');
  });

  it('does not link a URL inside a word', () => {
    expect(parseInline('xhttps://example.com').every((n) => n.type === 'text')).toBe(true);
  });

  it('nests distinct delimiters', () => {
    const nodes = parseInline('**a _b ~~c [d *e __f__ e* d](https://example.com) c~~ b_ a**');
    expect(depthOf(nodes)).toBe(MAX_INLINE_DEPTH);
    expect(textOf(nodes)).toBe('a b c d e f e d c b a');
  });

  it('keeps delimiters literal past MAX_INLINE_DEPTH', () => {
    expect(parseInline('**a** [b](https://example.com)', MAX_INLINE_DEPTH)).toEqual([
      { type: 'text', text: '**a** [b](' },
      {
        type: 'link',
        href: 'https://example.com/',
        children: [{ type: 'text', text: 'https://example.com' }],
      },
      { type: 'text', text: ')' },
    ]);
  });

  // Each input would take seconds or minutes in a parser that rescans for
  // closers; at 64 KiB (maxTextBytes) this one parses them within the
  // test's timeout. The assertions check what it makes of them.
  const SIZE = 65536;
  it.each([
    ['emphasis openers', '*a '.repeat(SIZE / 3), ['text']],
    ['underscores', '_a'.repeat(SIZE / 2), ['text']],
    ['asterisks', '*'.repeat(SIZE), ['text']],
    [
      'backticks of growing length',
      Array.from({ length: 300 }, (_, i) => '`'.repeat(i + 1) + 'a').join(''),
      // Each unmatched run is a literal node of its own, then its 'a'.
      Array.from({ length: 600 }, () => 'text'),
    ],
    ['backticks', '`'.repeat(SIZE), ['text']],
    ['brackets', '['.repeat(SIZE), ['text']],
    ['links', '[a]('.repeat(SIZE / 4), ['text']],
    ['angle brackets', '<'.repeat(SIZE), ['text']],
    // One URL up to the last character: the final '.' is trailing punctuation.
    ['URLs', 'https://a.'.repeat(SIZE / 10), ['link', 'text']],
    ['closing parentheses', 'https://a' + ')'.repeat(SIZE), ['link', 'text']],
  ])('keeps 64 KiB of %s as their text', (_name, text, types) => {
    const nodes = parseInline(text);
    expect(textOf(nodes)).toBe(text);
    expect(nodes.map((n) => n.type)).toEqual(types);
  });

  it('pairs 64 KiB of mixed delimiters with the next of their kind', () => {
    const nodes = parseInline('**_`[<~~'.repeat(SIZE / 8));
    expect(nodes.slice(0, 3)).toEqual([
      {
        type: 'strong',
        children: [
          { type: 'text', text: '_' },
          { type: 'text', text: '`' },
          { type: 'text', text: '[<~~' },
        ],
      },
      {
        type: 'em',
        children: [
          { type: 'text', text: '`' },
          { type: 'text', text: '[<~~**' },
        ],
      },
      { type: 'code', text: '[<~~**_' },
    ]);
    expect(nodes.at(-1)).toEqual({ type: 'text', text: '[<~~' });
  });
});
