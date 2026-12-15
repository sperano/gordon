import {
  act,
  fireEvent,
  render,
  screen,
  within,
} from "@testing-library/svelte";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import NotificationToasts from "./NotificationToasts.svelte";
import { note } from "./notifications.fixture";

const VISIBLE = 5000;

const FIRST = note({ id: "1", task: "7", title: "Fix it", project: "gordon" });
const SECOND = note({
  id: "2",
  task: "8",
  title: "Docs",
  project: "wiki",
  kind: "READY_TO_MERGE",
});

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(() => {
  vi.useRealTimers();
});

function setup(toasts = [FIRST, SECOND]) {
  const dismiss = vi.fn();
  const view = render(NotificationToasts, {
    toasts,
    dismiss,
    visibleMs: VISIBLE,
  });
  return {
    dismiss,
    view,
    stack: screen.getByRole("region", { name: "New notifications" }),
  };
}

async function advance(ms: number) {
  await act(() => vi.advanceTimersByTimeAsync(ms));
}

describe("NotificationToasts", () => {
  it("shows each toast's kind, project and a link to its task, in a polite live region", () => {
    const { stack } = setup();
    expect(stack.getAttribute("aria-live")).toBe("polite");
    const toasts = within(stack).getAllByRole("status");
    expect(
      toasts.map((t) => t.textContent?.replace(/\s+/g, " ").trim()),
    ).toEqual([
      "Waiting on you · gordon Fix it ✕",
      "Ready to merge · wiki Docs ✕",
    ]);
    expect(
      within(toasts[1])
        .getByRole("link", { name: "Docs" })
        .getAttribute("href"),
    ).toBe("/tasks/8");
  });

  it("starts the stack at the top it is given, the viewport's edge by default", async () => {
    const { stack, view } = setup();
    expect(stack.style.getPropertyValue("--toasts-top")).toBe("0px");
    await view.rerender({ top: 48 });
    expect(stack.style.getPropertyValue("--toasts-top")).toBe("48px");
  });

  it("dismisses a toast from its button or its link", async () => {
    const { dismiss } = setup();
    await fireEvent.click(screen.getByRole("button", { name: "Dismiss Docs" }));
    expect(dismiss.mock.calls).toEqual([["2"]]);
    await fireEvent.click(screen.getByRole("link", { name: "Fix it" }));
    expect(dismiss.mock.calls).toEqual([["2"], ["1"]]);
  });

  it("dismisses each toast once its time is up", async () => {
    const { dismiss } = setup();
    await advance(VISIBLE - 1);
    expect(dismiss).not.toHaveBeenCalled();
    await advance(1);
    expect(dismiss.mock.calls).toEqual([["1"], ["2"]]);
  });

  it("times a toast added later from its arrival", async () => {
    const { dismiss, view } = setup([FIRST]);
    await advance(VISIBLE - 1000);
    await view.rerender({ toasts: [FIRST, SECOND] });
    await advance(1000);
    expect(dismiss.mock.calls).toEqual([["1"]]);
    await view.rerender({ toasts: [SECOND] });
    await advance(VISIBLE - 1000);
    expect(dismiss.mock.calls).toEqual([["1"], ["2"]]);
  });

  it("forgets the timer of a toast removed before its time", async () => {
    const { dismiss, view } = setup();
    await view.rerender({ toasts: [SECOND] });
    await advance(VISIBLE);
    expect(dismiss.mock.calls).toEqual([["2"]]);
  });

  it("holds the toasts under the pointer, then gives them their whole time again", async () => {
    const { dismiss, stack } = setup();
    await advance(VISIBLE - 1);
    await fireEvent.mouseEnter(stack);
    await advance(VISIBLE * 2);
    expect(dismiss).not.toHaveBeenCalled();
    await fireEvent.mouseLeave(stack);
    await advance(VISIBLE - 1);
    expect(dismiss).not.toHaveBeenCalled();
    await advance(1);
    expect(dismiss.mock.calls).toEqual([["1"], ["2"]]);
  });

  it("holds the toasts while focus stays in them, and lets go when it leaves", async () => {
    const { dismiss } = setup();
    const link = screen.getByRole("link", { name: "Fix it" });
    const button = screen.getByRole("button", { name: "Dismiss Docs" });
    await fireEvent.focusIn(link);
    await fireEvent.focusOut(link, { relatedTarget: button });
    await advance(VISIBLE * 2);
    expect(dismiss).not.toHaveBeenCalled();
    await fireEvent.focusOut(button, { relatedTarget: document.body });
    await advance(VISIBLE);
    expect(dismiss.mock.calls).toEqual([["1"], ["2"]]);
  });

  it("keeps the hold of focus in the stack when the pointer leaves", async () => {
    const { dismiss, stack } = setup();
    const link = screen.getByRole("link", { name: "Fix it" });
    await fireEvent.focusIn(link);
    await fireEvent.mouseEnter(stack);
    await fireEvent.mouseLeave(stack);
    await advance(VISIBLE * 2);
    expect(dismiss).not.toHaveBeenCalled();
    await fireEvent.focusOut(link, { relatedTarget: document.body });
    await advance(VISIBLE);
    expect(dismiss.mock.calls).toEqual([["1"], ["2"]]);
  });

  it("keeps the hold of the pointer over the stack when focus leaves", async () => {
    const { dismiss, stack } = setup();
    const link = screen.getByRole("link", { name: "Fix it" });
    await fireEvent.mouseEnter(stack);
    await fireEvent.focusIn(link);
    await fireEvent.focusOut(link, { relatedTarget: null });
    await advance(VISIBLE * 2);
    expect(dismiss).not.toHaveBeenCalled();
    await fireEvent.mouseLeave(stack);
    await advance(VISIBLE);
    expect(dismiss.mock.calls).toEqual([["1"], ["2"]]);
  });

  it("lets go of the focus hold when the focused toast leaves without a focusout", async () => {
    const { dismiss, view } = setup();
    const button = screen.getByRole("button", { name: "Dismiss Docs" });
    button.focus();
    await advance(VISIBLE * 2);
    expect(dismiss).not.toHaveBeenCalled();
    await view.rerender({ toasts: [FIRST] });
    expect(document.activeElement).toBe(document.body);
    await advance(VISIBLE - 1);
    expect(dismiss).not.toHaveBeenCalled();
    await advance(1);
    expect(dismiss.mock.calls).toEqual([["1"]]);
  });

  it("keeps the focus hold when another toast leaves", async () => {
    const { dismiss, view } = setup();
    screen.getByRole("link", { name: "Fix it" }).focus();
    await view.rerender({ toasts: [FIRST] });
    await advance(VISIBLE * 2);
    expect(dismiss).not.toHaveBeenCalled();
  });

  it("dismisses nothing once removed from the page", async () => {
    const { dismiss, view } = setup();
    view.unmount();
    await advance(VISIBLE);
    expect(dismiss).not.toHaveBeenCalled();
  });
});
