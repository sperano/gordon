import { describe, expect, it } from "vitest";
import { note } from "./notifications.fixture";
import { addToasts, dropToast, MAX_TOASTS } from "./toasts";

const A = note({ id: "1", task: "1" });
const B = note({ id: "2", task: "2" });
const C = note({ id: "3", task: "3" });
const D = note({ id: "4", task: "4" });

describe("addToasts", () => {
  it("appends the arrived after the shown", () => {
    expect(addToasts([A], [B, C], null)).toEqual([A, B, C]);
  });

  it("leaves out the open task's and those already shown", () => {
    expect(addToasts([A], [A, B, C], "3")).toEqual([A, B]);
  });

  it("keeps the latest max", () => {
    expect(MAX_TOASTS).toBe(3);
    expect(addToasts([A, B], [C, D], null)).toEqual([B, C, D]);
    expect(addToasts([A], [B, C], null, 2)).toEqual([B, C]);
  });
});

describe("dropToast", () => {
  it("removes only the toast of that id", () => {
    expect(dropToast([A, B, C], "2")).toEqual([A, C]);
    expect(dropToast([A], "9")).toEqual([A]);
  });
});
