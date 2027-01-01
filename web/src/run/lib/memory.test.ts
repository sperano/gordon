import { describe, expect, it } from 'vitest';
import { formatPercent, memoryMeter, processWidth } from './memory';

const MIB = 1024 * 1024;

describe('memoryMeter', () => {
  it('splits the bar into anon, file without shmem, shmem and other, in percent of the limit', () => {
    const meter = memoryMeter({
      currentBytes: 1100 * MIB,
      maxBytes: 8000 * MIB,
      anonBytes: 400 * MIB,
      fileBytes: 600 * MIB,
      shmemBytes: 200 * MIB,
      top: [],
    });
    expect(meter.scaleBytes).toBe(8000 * MIB);
    expect(meter.percent).toBe(13.75);
    expect(meter.segments).toEqual([
      { kind: 'anon', bytes: 400 * MIB, width: 5 },
      { kind: 'file', bytes: 400 * MIB, width: 5 },
      { kind: 'shmem', bytes: 200 * MIB, width: 2.5 },
      { kind: 'other', bytes: 100 * MIB, width: 1.25 },
    ]);
  });

  it('leaves out the empty parts', () => {
    const meter = memoryMeter({
      currentBytes: 400 * MIB,
      maxBytes: 800 * MIB,
      anonBytes: 400 * MIB,
      fileBytes: 0,
      shmemBytes: 0,
      top: [],
    });
    expect(meter.segments).toEqual([{ kind: 'anon', bytes: 400 * MIB, width: 50 }]);
  });

  it('shows one in-use segment when the sample has neither anon nor file', () => {
    const meter = memoryMeter({ currentBytes: 200 * MIB, maxBytes: 800 * MIB, top: [] });
    expect(meter.segments).toEqual([{ kind: 'used', bytes: 200 * MIB, width: 25 }]);
  });

  it('scales an unlimited sample to its memory in use, with no percentage', () => {
    const meter = memoryMeter({ currentBytes: 300 * MIB, anonBytes: 300 * MIB, top: [] });
    expect(meter.scaleBytes).toBe(300 * MIB);
    expect(meter.percent).toBeUndefined();
    expect(meter.segments).toEqual([{ kind: 'anon', bytes: 300 * MIB, width: 100 }]);
  });

  it('takes shmem as the whole of file when file is not given', () => {
    const meter = memoryMeter({
      currentBytes: 100 * MIB,
      maxBytes: 100 * MIB,
      anonBytes: 50 * MIB,
      shmemBytes: 25 * MIB,
      top: [],
    });
    expect(meter.segments).toEqual([
      { kind: 'anon', bytes: 50 * MIB, width: 50 },
      { kind: 'shmem', bytes: 25 * MIB, width: 25 },
      { kind: 'other', bytes: 25 * MIB, width: 25 },
    ]);
  });

  it('never draws past the bar when the counters add up to more than the limit', () => {
    const meter = memoryMeter({
      currentBytes: 90 * MIB,
      maxBytes: 100 * MIB,
      anonBytes: 80 * MIB,
      fileBytes: 120 * MIB,
      top: [],
    });
    expect(meter.scaleBytes).toBe(200 * MIB);
    expect(meter.percent).toBe(90);
    expect(meter.segments).toEqual([
      { kind: 'anon', bytes: 80 * MIB, width: 40 },
      { kind: 'file', bytes: 120 * MIB, width: 60 },
    ]);
  });

  it('gives a zero limit no percentage and an empty sample no width', () => {
    const meter = memoryMeter({ currentBytes: 0, maxBytes: 0, top: [] });
    expect(meter.percent).toBeUndefined();
    expect(meter.segments).toEqual([]);
  });
});

describe('formatPercent', () => {
  it('rounds to whole percents and shows a small share as <1%', () => {
    expect(formatPercent(0)).toBe('0%');
    expect(formatPercent(0.13)).toBe('<1%');
    expect(formatPercent(1)).toBe('1%');
    expect(formatPercent(13.75)).toBe('14%');
    expect(formatPercent(100)).toBe('100%');
  });
});

describe('processWidth', () => {
  it('is the RSS in percent of the scale, at most the whole bar', () => {
    expect(processWidth(25, 100)).toBe(25);
    expect(processWidth(150, 100)).toBe(100);
    expect(processWidth(10, 0)).toBe(0);
  });
});
