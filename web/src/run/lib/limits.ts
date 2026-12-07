// The bounds of Lucarne's transcript contract (lucarne.transcript/v1,
// its ContractInfo): what an event can hold, which the conversation
// names when it shows a truncated field. Gordon stores a run's events
// within the same per-run bounds (internal/store, RunEventCaps).
import type { Limits } from './contract';

export const LIMITS: Limits = {
  maxLineBytes: 1048576,
  maxAttemptLogBytes: 67108864,
  maxTextBytes: 65536,
  maxToolInputBytes: 16384,
  maxToolOutputBytes: 32768,
  maxDiffBytes: 65536,
  maxRawBytes: 8192,
  maxPathBytes: 4096,
  maxLabelBytes: 256,
  maxEventsPerRun: 20000,
  maxRunBytes: 33554432,
  maxAttemptsPerRun: 16,
  maxReplayUpdates: 5000,
  maxClientQueue: 1024,
  maxSourceBytes: 65536,
  maxRunSourceBytes: 16777216,
  maxListedRuns: 1000,
};
