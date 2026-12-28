import { describe, expect, it } from "vitest";
import type { Fetch } from "./api";
import { EDIT_TITLE_MUTATION, MAX_TITLE_BYTES, titleApi, titleProblem } from "./title";

describe("titleApi", () => {
  it("sends editTitle and answers its task", async () => {
    const bodies: unknown[] = [];
    const fetchFn: Fetch = async (_input, init) => {
      bodies.push(JSON.parse(init.body as string));
      return new Response(JSON.stringify({ data: { editTitle: { id: "7", title: "New" } } }), { status: 200 });
    };
    expect(await titleApi(fetchFn).edit("7", "New")).toEqual({ id: "7", title: "New" });
    expect(bodies).toEqual([{ query: EDIT_TITLE_MUTATION, variables: { id: "7", title: "New" } }]);
  });

  it("fails with the API's error", async () => {
    const fetchFn: Fetch = async () =>
      new Response(JSON.stringify({ errors: [{ message: "the task is archived: it is read-only" }] }), {
        status: 200,
      });
    await expect(titleApi(fetchFn).edit("7", "x")).rejects.toThrow("the task is archived: it is read-only");
  });
});

describe("titleProblem", () => {
  it.each([
    ["", "A title is required."],
    ["   ", "A title is required."],
    ["é".repeat(MAX_TITLE_BYTES / 2 + 1), `The title is over ${MAX_TITLE_BYTES} bytes.`],
  ])("refuses %j", (title, problem) => {
    expect(titleProblem(title)).toBe(problem);
  });

  it("takes a title of exactly the limit once trimmed", () => {
    expect(titleProblem(`  ${"a".repeat(MAX_TITLE_BYTES)}  `)).toBeUndefined();
  });
});
