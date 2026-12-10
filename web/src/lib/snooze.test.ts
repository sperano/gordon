import { afterEach, describe, expect, it, vi } from "vitest";
import type { Fetch } from "./api";
import {
  dateStart,
  snoozable,
  snoozeApi,
  snoozeLabel,
  SNOOZE_MUTATION,
  UNSNOOZE_MUTATION,
  type SnoozeState,
} from "./snooze";

/** A fetch answering data, recording each request's body. */
function answering(data: unknown, bodies: unknown[]): Fetch {
  return async (_input, init) => {
    bodies.push(JSON.parse(init.body as string));
    return new Response(JSON.stringify({ data }), { status: 200 });
  };
}

const state: SnoozeState = {
  id: "7",
  snoozedUntil: "2026-12-15T12:00:00Z",
  snoozedUntilUnblocked: false,
  openBlockers: 0,
};

describe("snoozeApi", () => {
  it.each([
    [{ days: 5 }],
    [{ until: "2027-01-04T08:00:00.000Z" }],
    [{ untilUnblocked: true as const }],
  ])("sends the choice %o as snoozeTask", async (choice) => {
    const bodies: unknown[] = [];
    expect(
      await snoozeApi(answering({ snoozeTask: state }, bodies)).snooze(
        "7",
        choice,
      ),
    ).toEqual(state);
    expect(bodies).toEqual([
      { query: SNOOZE_MUTATION, variables: { id: "7", ...choice } },
    ]);
  });

  it("sends unsnoozeTask", async () => {
    const bodies: unknown[] = [];
    const none = { ...state, snoozedUntil: null };
    expect(
      await snoozeApi(answering({ unsnoozeTask: none }, bodies)).unsnooze("7"),
    ).toEqual(none);
    expect(bodies).toEqual([
      { query: UNSNOOZE_MUTATION, variables: { id: "7" } },
    ]);
  });
});

describe("dateStart", () => {
  afterEach(() => {
    vi.unstubAllEnvs();
  });

  it("is the start of the day in the local time zone", () => {
    // Not UTC (the suite's zone), so a UTC midnight fails.
    vi.stubEnv("TZ", "America/Toronto");
    expect(dateStart("2027-01-04")).toBe("2027-01-04T05:00:00.000Z");
  });

  it.each(["", "2027-1-4", "tomorrow", "2027-13-45"])(
    "is undefined for %j",
    (value) => {
      expect(dateStart(value)).toBeUndefined();
    },
  );
});

describe("snoozeLabel", () => {
  it("says a snooze until unblocked", () => {
    expect(
      snoozeLabel({ snoozedUntil: null, snoozedUntilUnblocked: true }),
    ).toBe("snoozed until unblocked");
  });

  it("says a timed snooze with its date", () => {
    const until = "2027-01-04T12:00:00Z";
    expect(
      snoozeLabel({ snoozedUntil: until, snoozedUntilUnblocked: false }),
    ).toBe(
      `snoozed until ${new Date(until).toLocaleDateString(undefined, { dateStyle: "medium" })}`,
    );
  });

  it("says nothing without a snooze", () => {
    expect(
      snoozeLabel({ snoozedUntil: null, snoozedUntilUnblocked: false }),
    ).toBeUndefined();
    expect(snoozeLabel({})).toBeUndefined();
  });
});

describe("snoozable", () => {
  it.each([
    ["WAITING_ON_YOU", false, true],
    ["REVIEW", false, true],
    ["BACKLOG", false, true],
    ["DONE", false, false],
    ["WONT_DO", false, false],
    ["REVIEW", true, false],
  ] as const)(
    "a %s task (archived %s) takes a snooze: %s",
    (status, archived, want) => {
      expect(snoozable({ status, archived })).toBe(want);
    },
  );
});
