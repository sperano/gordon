// A run's output as Gordon stores it (the web API's RunStream and its
// events: Lucarne's transcript contract as JSON text), held for the
// conversation view. Gordon's stream and pages deliver the events in
// position order; the run keeps each event once, by position and by id.
import { EVENT_KINDS, type Attempt, type EventKind, type Run, type TranscriptEvent } from './contract';
import { ConversationBuilder, type Conversation } from './conversation';

/** A run stream's header as the web API sends it (GraphQL and the task stream). */
export interface RunStreamData {
  readonly taskUid: string;
  readonly runName: string;
  /** Lucarne's Run as JSON text; null or absent before the first snapshot. */
  readonly run?: string | null;
  /** Lucarne's Attempt of each attempt, as JSON text. */
  readonly attempts: readonly string[];
  readonly events: number;
  readonly dropped: number;
  readonly sourceDropped: number;
  /** Why nothing more will come; empty while the run is followed. */
  readonly ended: string;
  readonly createdAt: string;
  readonly updatedAt: string;
}

/** A header with its JSON decoded; what could not be read is left out. */
export interface StreamHeader {
  readonly taskUid: string;
  readonly runName: string;
  readonly run: Run | undefined;
  readonly attempts: readonly Attempt[];
  readonly events: number;
  readonly dropped: number;
  readonly sourceDropped: number;
  readonly ended: string;
  readonly createdAt: string;
  readonly updatedAt: string;
}

/** The payload field each event kind carries. */
const PAYLOAD_FIELDS: Readonly<Record<EventKind, string>> = {
  message: 'message',
  tool_call: 'toolCall',
  tool_progress: 'toolProgress',
  tool_result: 'toolResult',
  edit: 'edit',
  usage: 'usage',
  error: 'error',
  lifecycle: 'lifecycle',
  raw: 'raw',
  gap: 'gap',
};

function parse(text: string): unknown {
  try {
    return JSON.parse(text);
  } catch {
    return undefined;
  }
}

function isObject(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

/**
 * The event of value (an object or its JSON text) when it has what the
 * conversation relies on: a string id and attempt, a known kind with its
 * payload, and a source; undefined otherwise. Gordon stores the events as
 * Lucarne validated and sent them, so this guards a page against one bad
 * row, not against the contract.
 */
export function decodeEvent(value: unknown): TranscriptEvent | undefined {
  const event = typeof value === 'string' ? parse(value) : value;
  if (!isObject(event) || typeof event.id !== 'string' || typeof event.attempt !== 'string') return undefined;
  const kind = event.kind;
  if (!(EVENT_KINDS as readonly unknown[]).includes(kind)) return undefined;
  if (!isObject(event[PAYLOAD_FIELDS[kind as EventKind]]) || !isObject(event.source)) return undefined;
  return event as unknown as TranscriptEvent;
}

/** The header of data, its run and attempts decoded; an attempt that is not an object with a string id and an object coverage is left out. */
export function decodeHeader(data: RunStreamData): StreamHeader {
  const run = data.run == null ? undefined : parse(data.run);
  const attempts: Attempt[] = [];
  for (const text of data.attempts) {
    const attempt = parse(text);
    if (isObject(attempt) && typeof attempt.id === 'string' && isObject(attempt.coverage)) {
      attempts.push(attempt as unknown as Attempt);
    }
  }
  return {
    taskUid: data.taskUid,
    runName: data.runName,
    run: isObject(run) ? (run as unknown as Run) : undefined,
    attempts,
    events: data.events,
    dropped: data.dropped,
    sourceDropped: data.sourceDropped,
    ended: data.ended,
    createdAt: data.createdAt,
    updatedAt: data.updatedAt,
  };
}

/** What the run view renders at one moment; replaced, never changed. */
export interface StoredRunView {
  readonly header: StreamHeader;
  /** How many events the run holds; malformed counts those left out. */
  readonly held: number;
  readonly malformed: number;
  /** The conversation of an attempt, the same object while it does not change. */
  readonly conversationOf: (attemptId: string) => Conversation;
}

/** One run stream as the page holds it: its header and the events received so far. */
export class StoredRun {
  private header: StreamHeader;
  private readonly events: TranscriptEvent[] = [];
  private readonly ids = new Set<string>();
  private readonly builders = new Map<string, ConversationBuilder>();
  private lastPos = 0;
  private received = 0;
  private malformed = 0;
  private current: StoredRunView | undefined;

  constructor(header: StreamHeader) {
    this.header = header;
  }

  /** The position of the last event received: the next page starts after it. */
  get position(): number {
    return this.lastPos;
  }

  /** Whether the run has ended and every event it stored was received. */
  get complete(): boolean {
    return this.header.ended !== '' && this.received >= this.header.events;
  }

  /** Replaces the header (a newer state of the stream). */
  setHeader(header: StreamHeader): void {
    this.header = header;
    this.current = undefined;
  }

  /**
   * Adds the event stored at pos. One at or before the last position is
   * already held and is ignored, as is a second event with an id held;
   * an event that cannot be read is counted and left out.
   */
  add(pos: number, value: unknown): void {
    if (pos <= this.lastPos) return;
    this.lastPos = pos;
    this.received++;
    this.current = undefined;
    const event = decodeEvent(value);
    if (event === undefined) {
      this.malformed++;
      return;
    }
    if (this.ids.has(event.id)) return;
    this.ids.add(event.id);
    this.events.push(event);
    this.builders.get(event.attempt)?.add(event);
  }

  /** The run as it is now, the same object until the next change. */
  view(): StoredRunView {
    this.current ??= {
      header: this.header,
      held: this.events.length,
      malformed: this.malformed,
      conversationOf: (id) => this.builderOf(id).view(),
    };
    return this.current;
  }

  private builderOf(attemptId: string): ConversationBuilder {
    let builder = this.builders.get(attemptId);
    if (!builder) {
      builder = new ConversationBuilder();
      for (const event of this.events) if (event.attempt === attemptId) builder.add(event);
      this.builders.set(attemptId, builder);
    }
    return builder;
  }
}
