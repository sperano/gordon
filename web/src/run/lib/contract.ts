// Lucarne transcript and API contract, version 1: the TypeScript mirror of
// internal/podlog/contract/v1/transcript.schema.json and its Go package,
// whose README.md is the specification. contract.test.ts holds this copy to
// the schema: its objects' fields, their optionality, enums and payloads.

export const SCHEMA_VERSION = 'lucarne.transcript/v1';
export const API_PREFIX = '/api/v1';

export const EVENT_KINDS = [
  'message',
  'tool_call',
  'tool_progress',
  'tool_result',
  'edit',
  'usage',
  'error',
  'lifecycle',
  'raw',
  'gap',
] as const;
export type EventKind = (typeof EVENT_KINDS)[number];

export const RUN_PHASES = [
  'pending',
  'waiting',
  'running',
  'succeeded',
  'failed',
  'unknown',
] as const;
export type RunPhase = (typeof RUN_PHASES)[number];

export const RUNNER_KINDS = ['claude-code', 'codex', 'opencode', 'unknown'] as const;
export type RunnerKind = (typeof RUNNER_KINDS)[number];

export const CONTAINER_STATES = ['waiting', 'running', 'terminated', 'unknown'] as const;
// The type of ContainerState.state: ContainerStateState would repeat the word, hence Kind; Coverage.state is CoverageState.
export type ContainerStateKind = (typeof CONTAINER_STATES)[number];

export const COVERAGE_STATES = ['pending', 'following', 'ended', 'unavailable', 'expired'] as const;
export type CoverageState = (typeof COVERAGE_STATES)[number];

export const ERROR_CODES = [
  'invalid_run_key',
  'run_not_found',
  'not_implemented',
  'internal',
  'not_found',
  'method_not_allowed',
  'unavailable',
  'invalid_event_id',
  'source_not_found',
  'cost_not_found',
] as const;
export type ErrorCode = (typeof ERROR_CODES)[number];

export const MESSAGE_ROLES = ['user', 'assistant'] as const;
export type MessageRole = (typeof MESSAGE_ROLES)[number];

export const MESSAGE_TYPES = ['text', 'reasoning'] as const;
export type MessageType = (typeof MESSAGE_TYPES)[number];

export const TOOL_RESULT_STATUSES = ['ok', 'error', 'declined', 'unknown'] as const;
export type ToolResultStatus = (typeof TOOL_RESULT_STATUSES)[number];

export const TOOL_PROGRESS_PHASES = [
  'started',
  'running',
  'completed',
  'failed',
  'killed',
  'unknown',
] as const;
export type ToolProgressPhase = (typeof TOOL_PROGRESS_PHASES)[number];

export const MEDIA_KINDS = ['image', 'document'] as const;
export type MediaKind = (typeof MEDIA_KINDS)[number];

export const EDIT_CHANGES = ['add', 'update', 'delete', 'unknown'] as const;
export type EditChange = (typeof EDIT_CHANGES)[number];

export const USAGE_SCOPES = ['message', 'step', 'turn', 'session'] as const;
export type UsageScope = (typeof USAGE_SCOPES)[number];

export const LIFECYCLE_PHASES = [
  'setup_started',
  'setup_completed',
  'setup_failed',
  'session_started',
  'step_started',
  'step_completed',
  'turn_started',
  'turn_completed',
  'turn_failed',
  'compacted',
  'thinking',
  'session_completed',
  'rate_limit_status',
  'runner_notice',
  'limit_hit',
  'kelos_outputs',
  'memory_sample',
] as const;
export type LifecyclePhase = (typeof LIFECYCLE_PHASES)[number];

export const RAW_REASONS = [
  'text',
  'malformed_json',
  'unknown_type',
  'unsupported',
  'oversized',
] as const;
export type RawReason = (typeof RAW_REASONS)[number];

export const GAP_REASONS = [
  'source_truncated',
  'read_interrupted',
  'input_limit',
  'attempt_expired',
] as const;
export type GapReason = (typeof GAP_REASONS)[number];

export const RESET_REASONS = [
  'epoch_changed',
  'replay_expired',
  'client_too_slow',
  'bad_cursor',
] as const;
export type ResetReason = (typeof RESET_REASONS)[number];

/** run_finished: a terminal run phase and every attempt ended or expired. */
export const END_REASONS = ['run_finished', 'run_deleted'] as const;
export type EndReason = (typeof END_REASONS)[number];

/** SSE event names on a run's stream. */
export const SSE_EVENTS = {
  transcript: 'transcript',
  attempt: 'attempt',
  run: 'run',
  reset: 'reset',
  end: 'end',
  live: 'live',
} as const;

/** RFC 3339 in UTC, as the source gave it. */
export type Time = string;

export interface RunKey {
  readonly cluster: string;
  readonly namespace: string;
  readonly taskUID: string;
}

export interface AttemptKey {
  readonly podUID: string;
  readonly container: string;
  readonly restart: number;
}

export interface Run {
  readonly key: RunKey;
  readonly taskName: string;
  readonly runner?: RunnerKind;
  readonly phase: RunPhase;
  readonly deleted?: boolean;
  readonly created?: Time;
  readonly started?: Time;
  readonly completed?: Time;
}

export interface Runner {
  readonly kind: RunnerKind;
  readonly version?: string;
}

export interface ContainerState {
  readonly state: ContainerStateKind;
  readonly exitCode?: number;
  readonly reason?: string;
  readonly startedAt?: Time;
  readonly finishedAt?: Time;
}

export interface Coverage {
  readonly state: CoverageState;
  readonly lines: number;
  readonly gaps: number;
  readonly truncatedLines: number;
  readonly reason?: string;
}

export interface Attempt {
  readonly id: string;
  readonly key: AttemptKey;
  readonly podName: string;
  readonly nodeName?: string;
  readonly runner: Runner;
  readonly container: ContainerState;
  readonly coverage: Coverage;
}

export interface Stream {
  readonly epoch: string;
  readonly lastSeq: number;
  readonly droppedEvents: number;
}

export interface Limits {
  readonly maxLineBytes: number;
  readonly maxAttemptLogBytes: number;
  readonly maxTextBytes: number;
  readonly maxToolInputBytes: number;
  readonly maxToolOutputBytes: number;
  readonly maxDiffBytes: number;
  readonly maxRawBytes: number;
  readonly maxPathBytes: number;
  readonly maxLabelBytes: number;
  readonly maxEventsPerRun: number;
  readonly maxRunBytes: number;
  readonly maxAttemptsPerRun: number;
  readonly maxReplayUpdates: number;
  readonly maxClientQueue: number;
  readonly maxSourceBytes: number;
  readonly maxRunSourceBytes: number;
  readonly maxListedRuns: number;
}

export interface Source {
  readonly line: number;
  readonly part: number;
  readonly type?: string;
  readonly logTime?: Time;
  readonly runnerTime?: Time;
}

export interface Message {
  readonly role: MessageRole;
  readonly type: MessageType;
  readonly text: string;
  readonly messageId?: string;
  /** The images and documents that came with the text, in source order: never their bytes. */
  readonly media?: readonly Media[];
}

export interface ToolCall {
  readonly callId: string;
  readonly name: string;
  readonly input?: unknown;
  readonly inputText?: string;
  readonly title?: string;
  readonly parentCallId?: string;
}

export interface ToolProgress {
  readonly callId: string;
  readonly phase: ToolProgressPhase;
  readonly elapsedMs?: number;
  readonly detail?: string;
  readonly subtype?: string;
  readonly background?: boolean;
}

export interface ToolResult {
  readonly callId: string;
  readonly status: ToolResultStatus;
  readonly output?: string;
  readonly exitCode?: number;
  /** The result's images and documents, in source order: never their bytes. */
  readonly media?: readonly Media[];
}

/** An image or document a message or tool result carried; byteSize only for a base64 source. */
export interface Media {
  readonly type: MediaKind;
  readonly mediaType?: string;
  readonly byteSize?: number;
  /** A document's title; an image has none. */
  readonly title?: string;
}

export interface Edit {
  readonly callId?: string;
  readonly path: string;
  readonly change: EditChange;
  readonly diff?: string;
  readonly before?: string;
  readonly after?: string;
}

export interface Usage {
  readonly scope: UsageScope;
  readonly inputTokens?: number;
  readonly outputTokens?: number;
  readonly cacheReadTokens?: number;
  readonly cacheWriteTokens?: number;
  readonly reasoningTokens?: number;
  readonly totalTokens?: number;
  /** The source's cost as a decimal string, never a float. */
  readonly costUSD?: string;
  readonly durationMs?: number;
  readonly apiDurationMs?: number;
  readonly turns?: number;
}

export interface Retry {
  readonly attempt: number;
  readonly max?: number;
  readonly delayMs?: number;
}

export interface ErrorInfo {
  readonly message: string;
  readonly code?: string;
  readonly status?: number;
  readonly retry?: Retry;
}

export interface Output {
  readonly key: string;
  readonly value: string;
}

export interface Lifecycle {
  readonly phase: LifecyclePhase;
  readonly sessionId?: string;
  readonly model?: string;
  readonly runnerVersion?: string;
  readonly subtype?: string;
  readonly isError?: boolean;
  readonly stopReason?: string;
  readonly exitCode?: number;
  readonly detail?: string;
  readonly outputs?: readonly Output[];
  readonly memory?: Memory;
}

export interface Memory {
  readonly currentBytes: number;
  readonly maxBytes?: number;
  readonly anonBytes?: number;
  readonly fileBytes?: number;
  readonly shmemBytes?: number;
  readonly top: readonly MemoryProcess[];
}

export interface MemoryProcess {
  readonly pid: number;
  readonly name: string;
  readonly rssBytes: number;
}

export interface Raw {
  readonly reason: RawReason;
  readonly text: string;
  readonly bytes: number;
}

export interface Gap {
  readonly reason: GapReason;
  readonly lines?: number;
  readonly detail?: string;
}

export interface EventBase {
  readonly seq: number;
  readonly id: string;
  readonly attempt: string;
  readonly kind: EventKind;
  readonly source: Source;
  readonly truncated?: readonly string[];
}

/** The payload field of each event kind. */
export interface EventPayloads {
  message: { readonly message: Message };
  tool_call: { readonly toolCall: ToolCall };
  tool_progress: { readonly toolProgress: ToolProgress };
  tool_result: { readonly toolResult: ToolResult };
  edit: { readonly edit: Edit };
  usage: { readonly usage: Usage };
  error: { readonly error: ErrorInfo };
  lifecycle: { readonly lifecycle: Lifecycle };
  raw: { readonly raw: Raw };
  gap: { readonly gap: Gap };
}

export type TranscriptEvent = {
  [K in EventKind]: EventBase & { readonly kind: K } & EventPayloads[K];
}[EventKind];

export interface Snapshot {
  readonly schema: typeof SCHEMA_VERSION;
  readonly run: Run;
  readonly attempts: readonly Attempt[];
  readonly events: readonly TranscriptEvent[];
  readonly stream: Stream;
  readonly limits: Limits;
}

export interface AttemptUpdate {
  readonly seq: number;
  readonly attempt: Attempt;
}

export interface RunUpdate {
  readonly seq: number;
  readonly run: Run;
}

export interface Reset {
  readonly epoch: string;
  readonly reason: ResetReason;
}

export interface End {
  readonly seq: number;
  readonly reason: EndReason;
}

/** Sent once after a stream's replay: updates after lastSeq are new. */
export interface Live {
  readonly lastSeq: number;
}

export interface ErrorResponse {
  readonly error: { readonly code: ErrorCode; readonly message: string };
}

/** The log line an event came from, as the runner wrote it. */
export interface SourceLine {
  readonly schema: typeof SCHEMA_VERSION;
  readonly attempt: string;
  readonly origin: string;
  readonly line: number;
  /** The line without its timestamp prefix, cut to maxSourceBytes. */
  readonly text: string;
  /** The whole line's length in bytes: more than text holds when it was cut. */
  readonly bytes: number;
}

/** The runs of the allowlisted namespaces, newest first, at most maxListedRuns. */
export interface RunList {
  readonly schema: typeof SCHEMA_VERSION;
  readonly runs: readonly Run[];
  /** The older runs left out past maxListedRuns. */
  readonly omittedRuns: number;
}

export const COST_STATUSES = ['complete', 'partial', 'unknown', 'none'] as const;
/** complete: every request priced; partial: a lower bound; unknown: no estimate, never zero; none: no model used. */
export type CostStatus = (typeof COST_STATUSES)[number];

/** An estimate: unknown has no amount; notes say what lowers its coverage. */
export interface CostEstimate {
  readonly status: CostStatus;
  /** A plain decimal string, never a float. */
  readonly estimatedUSD?: string;
  readonly notes: readonly string[];
}

export interface CostCategory {
  readonly category: string;
  readonly tokens: number;
  readonly estimatedUSD?: string;
  /** Some of its tokens have no price. */
  readonly unpriced?: boolean;
}

export interface CostPrices {
  readonly version: string;
  readonly verifiedAt: string;
}

export interface CostAssumption {
  readonly code: string;
  readonly text: string;
}

/** A run's estimated API-equivalent cost and its task's to date, as Sillage reports it: not what was billed. */
export interface RunCost {
  readonly schema: typeof SCHEMA_VERSION;
  /** False while more usage of the run may still arrive. */
  readonly final: boolean;
  readonly run: CostEstimate;
  readonly categories: readonly CostCategory[];
  readonly total: CostEstimate;
  /** How many runs total covers. */
  readonly runs: number;
  readonly prices: CostPrices;
  readonly assumptions: readonly CostAssumption[];
  /** Sillage's page of the task's cost. */
  readonly breakdownURL?: string;
}

export interface ContractInfo {
  readonly schema: typeof SCHEMA_VERSION;
  readonly limits: Limits;
}

/** The document types the schema validates, by definition name. */
export interface Documents {
  Snapshot: Snapshot;
  Event: TranscriptEvent;
  AttemptUpdate: AttemptUpdate;
  RunUpdate: RunUpdate;
  Reset: Reset;
  End: End;
  Live: Live;
  ErrorResponse: ErrorResponse;
  ContractInfo: ContractInfo;
  SourceLine: SourceLine;
  RunList: RunList;
  RunCost: RunCost;
}
export type DocumentName = keyof Documents;
