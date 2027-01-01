// The memory meter's model: a memory sample (the agent container's cgroup
// memory, as the kelos-memory sampler logged it) as the parts of one bar.
// It derives nothing the sample did not give: without anon or file there
// is no breakdown, and without a limit no percentage.
import type { Memory } from './contract';

/** The part of memory a segment of the bar shows. */
export type SegmentKind = 'anon' | 'file' | 'shmem' | 'other' | 'used';

export interface MeterSegment {
  readonly kind: SegmentKind;
  readonly bytes: number;
  /** Its width, in percent of the bar. */
  readonly width: number;
}

export interface MemoryMeter {
  /** What the bar's full width stands for: the limit, or the memory in use without one. */
  readonly scaleBytes: number;
  /** The memory in use, in percent of the limit; undefined without a limit. */
  readonly percent: number | undefined;
  readonly segments: readonly MeterSegment[];
}

export const SEGMENT_LABELS: Record<SegmentKind, string> = {
  anon: 'anon',
  file: 'file',
  shmem: 'shmem',
  other: 'other',
  used: 'in use',
};

const PERCENT = 100;

/**
 * The bar of a sample, in order anon, file, shmem, other. The cgroup counts
 * shmem within file, so file's segment is the rest of it; other is what
 * current holds beyond anon and file (kernel memory). A sample with neither
 * anon nor file is one "in use" segment.
 */
export function memoryMeter(m: Memory): MemoryMeter {
  const parts = breakdown(m);
  const total = parts.reduce((sum, p) => sum + p.bytes, 0);
  // Counters read a moment apart can add up to more than current, or current pass the limit.
  const scaleBytes = Math.max(m.maxBytes ?? m.currentBytes, m.currentBytes, total);
  return {
    scaleBytes,
    percent: m.maxBytes === undefined || m.maxBytes === 0 ? undefined : (m.currentBytes * PERCENT) / m.maxBytes,
    segments: parts
      .filter((p) => p.bytes > 0)
      .map((p) => ({ ...p, width: scaleBytes === 0 ? 0 : (p.bytes * PERCENT) / scaleBytes })),
  };
}

function breakdown(m: Memory): { kind: SegmentKind; bytes: number }[] {
  if (m.anonBytes === undefined && m.fileBytes === undefined) {
    return [{ kind: 'used', bytes: m.currentBytes }];
  }
  const anon = m.anonBytes ?? 0;
  const shmem = m.shmemBytes ?? 0;
  // Without file, shmem is all of file the sample gave.
  const file = Math.max(m.fileBytes ?? shmem, shmem);
  return [
    { kind: 'anon', bytes: anon },
    { kind: 'file', bytes: file - shmem },
    { kind: 'shmem', bytes: shmem },
    { kind: 'other', bytes: Math.max(0, m.currentBytes - anon - file) },
  ];
}

/** A percentage to show: whole percents, "<1%" for a small non-zero share. */
export function formatPercent(percent: number): string {
  if (percent > 0 && percent < 1) return '<1%';
  return `${String(Math.round(percent))}%`;
}

/** What a process's bar shows: its RSS in percent of the meter's scale. */
export function processWidth(rssBytes: number, scaleBytes: number): number {
  return scaleBytes === 0 ? 0 : Math.min(PERCENT, (rssBytes * PERCENT) / scaleBytes);
}
