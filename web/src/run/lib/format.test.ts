import { describe, expect, it } from 'vitest';
import { formatBytes, formatCount, formatDuration, formatTime, utf8Length } from './format';

describe('formats', () => {
  it('formats counts, durations, sizes and times', () => {
    expect(formatCount(48384)).toBe('48,384');
    expect(formatDuration(850)).toBe('850 ms');
    expect(formatDuration(48210)).toBe('48.2 s');
    expect(formatDuration(185000)).toBe('3 min 05 s');
    expect(formatBytes(512)).toBe('512 B');
    expect(formatBytes(8192)).toBe('8 KiB');
    expect(formatBytes(1536 * 1024)).toBe('1.5 MiB');
    expect(formatBytes(8192 * 1024 * 1024)).toBe('8 GiB');
    expect(formatBytes(2355 * 1024 * 1024)).toBe('2.3 GiB');
  });

  it('shows a time to the minute in the reader\'s time zone (UTC under test), and an unparsable one as given', () => {
    expect(formatTime('2026-12-08T08:03:28.529889Z')).toBe('Dec 8, 2026, 08:03 UTC');
    expect(formatTime('2026-12-08T20:03:00-05:00')).toBe('Dec 9, 2026, 01:03 UTC');
    expect(formatTime('later')).toBe('later');
  });

  it('rounds before choosing the unit', () => {
    expect(formatDuration(59940)).toBe('59.9 s');
    expect(formatDuration(59960)).toBe('1 min 00 s');
    expect(formatDuration(119960)).toBe('2 min 00 s');
    expect(formatBytes(1023 * 1024 + 1000)).toBe('1 MiB');
    expect(formatBytes(1048575)).toBe('1 MiB');
    expect(formatBytes(1023 * 1024 + 50)).toBe('1023 KiB');
    expect(formatBytes(1023 * 1024 + 60)).toBe('1023.1 KiB');
    expect(formatBytes(1023.96 * 1024 * 1024)).toBe('1 GiB');
    expect(formatBytes(1023.9 * 1024 * 1024)).toBe('1023.9 MiB');
  });

  it('counts UTF-8 bytes', () => {
    expect(utf8Length('é')).toBe(2);
    expect(utf8Length('')).toBe(0);
  });
});
