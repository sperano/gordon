import { describe, expect, it } from "vitest";
import type { Fetch } from "./api";
import {
  PRIORITIES,
  PRIORITY_MUTATION,
  priorityApi,
  priorityChip,
  priorityLabel,
  type PriorityState,
} from "./priority";

/** A fetch answering data, recording each request's body. */
function answering(data: unknown, bodies: unknown[]): Fetch {
  return async (_input, init) => {
    bodies.push(JSON.parse(init.body as string));
    return new Response(JSON.stringify({ data }), { status: 200 });
  };
}

describe("priorityApi", () => {
  it("declares the priority variable non-null, as setPriority takes it", () => {
    expect(PRIORITY_MUTATION).toBe(
      `mutation SetPriority($id: ID!, $priority: TaskPriority!) {
  setPriority(id: $id, priority: $priority) { id priority }
}`,
    );
  });

  it.each([["URGENT" as const], ["NORMAL" as const]])(
    "sends %s as setPriority and answers its task",
    async (priority) => {
      const bodies: unknown[] = [];
      const state: PriorityState = { id: "7", priority };
      expect(
        await priorityApi(answering({ setPriority: state }, bodies)).set(
          "7",
          priority,
        ),
      ).toEqual(state);
      expect(bodies).toEqual([
        { query: PRIORITY_MUTATION, variables: { id: "7", priority } },
      ]);
    },
  );

  it("fails with the API's error", async () => {
    const fetchFn: Fetch = async () =>
      new Response(
        JSON.stringify({ errors: [{ message: "the task is archived: it is read-only" }] }),
        { status: 200 },
      );
    await expect(priorityApi(fetchFn).set("7", "LOW")).rejects.toThrow(
      "the task is archived: it is read-only",
    );
  });
});

describe("priority display", () => {
  it("lists the four priorities lowest first", () => {
    expect([...PRIORITIES]).toEqual(["LOW", "NORMAL", "HIGH", "URGENT"]);
  });

  it.each([
    ["LOW" as const, "low", "chip"],
    ["NORMAL" as const, "normal", "chip info"],
    ["HIGH" as const, "high", "chip warning"],
    ["URGENT" as const, "urgent", "chip danger"],
  ])("draws %s as %s in %s", (priority, label, chip) => {
    expect(priorityLabel(priority)).toBe(label);
    expect(priorityChip(priority)).toBe(chip);
  });
});
