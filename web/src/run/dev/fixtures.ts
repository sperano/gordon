// The runner fixtures as Lucarne's adapters normalize them (their golden
// files, copied into goldens/): what the conversation's tests render.
// Not part of the app build.
import type { TranscriptEvent } from '../lib/contract';

const goldens = import.meta.glob<TranscriptEvent[]>('./goldens/*.golden.json', {
  eager: true,
  import: 'default',
});

const GOLDEN_PATH = /\/goldens\/([a-z]+)-([a-z-]+)\.golden\.json$/;

export interface FixtureRun {
  /** The adapter: claude, codex or opencode. */
  readonly adapter: string;
  readonly scenario: string;
  readonly events: readonly TranscriptEvent[];
}

/** Every golden file as a run, by adapter then scenario. */
export const FIXTURE_RUNS: readonly FixtureRun[] = Object.entries(goldens)
  .map(([path, events]) => {
    const match = GOLDEN_PATH.exec(path);
    if (!match?.[1] || !match[2]) throw new Error(`not a golden file: ${path}`);
    return { adapter: match[1], scenario: match[2], events };
  })
  .sort((a, b) => `${a.adapter}/${a.scenario}`.localeCompare(`${b.adapter}/${b.scenario}`));
