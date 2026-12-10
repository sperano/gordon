import { fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, describe, expect, it, vi } from 'vitest';
import CopyButton from './CopyButton.svelte';

/** CopyButton's OUTCOME_MS: how long it says what became of a copy. */
const OUTCOME_MS = 2000;

function clipboard(writeText: (text: string) => Promise<void>) {
  Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
}

describe('CopyButton', () => {
  afterEach(() => {
    Reflect.deleteProperty(navigator, 'clipboard');
  });

  it('copies the text computed when pressed and says so', async () => {
    const write = vi.fn(() => Promise.resolve());
    clipboard(write);
    let text = 'first';
    render(CopyButton, { label: 'Copy the ID', text: () => text });
    text = 'second';
    await fireEvent.click(screen.getByRole('button', { name: 'Copy the ID' }));
    expect(write).toHaveBeenCalledWith('second');
    expect(await screen.findByText('Copied')).toBeTruthy();
  });

  it.each([
    ['a copy', 'Copied', () => Promise.resolve()],
    ['a refusal', 'The browser refused to copy', () => Promise.reject(new DOMException('denied'))],
  ])(
    'says %s for the whole outcome time, even when it repeats the last',
    async (_, said, writeText) => {
      vi.useFakeTimers();
      try {
        clipboard(writeText);
        render(CopyButton, { label: 'Copy', text: () => 'x' });
        const button = screen.getByRole('button', { name: 'Copy' });
        await fireEvent.click(button);
        await vi.advanceTimersByTimeAsync(OUTCOME_MS - 1);
        await fireEvent.click(button);
        await vi.advanceTimersByTimeAsync(OUTCOME_MS - 1);
        expect(screen.getByText(said)).toBeTruthy();
        await vi.advanceTimersByTimeAsync(1);
        expect(screen.queryByText(said)).toBeNull();
      } finally {
        vi.useRealTimers();
      }
    },
  );

  it('says when the browser refuses', async () => {
    clipboard(() => Promise.reject(new DOMException('denied')));
    render(CopyButton, { label: 'Copy', text: () => 'x' });
    await fireEvent.click(screen.getByRole('button', { name: 'Copy' }));
    expect(await screen.findByText('The browser refused to copy')).toBeTruthy();
  });

  it('says the browser refused where there is no clipboard', async () => {
    render(CopyButton, { label: 'Copy', text: () => 'x' });
    await fireEvent.click(screen.getByRole('button', { name: 'Copy' }));
    expect(await screen.findByText('The browser refused to copy')).toBeTruthy();
  });
});
