import { fireEvent, render, screen } from "@testing-library/svelte";
import { describe, expect, it, vi } from "vitest";
import TaskTitle from "./TaskTitle.svelte";
import { thread } from "./thread.fixture";
import type { TitleApi } from "./title";

function task(over: Partial<ReturnType<typeof thread>["task"]> = {}) {
  return { ...thread().task, title: "Old title", ...over };
}

function field(): HTMLInputElement {
  return screen.getByRole("textbox", { name: "Title" }) as HTMLInputElement;
}

describe("TaskTitle", () => {
  it("shows the title as text without an editor", () => {
    render(TaskTitle, { task: task() });
    expect(screen.getByRole("heading", { level: 2 }).textContent).toBe("Old title");
    expect(screen.queryByRole("button")).toBeNull();
  });

  it("shows an archived task's title as text, even with an editor", () => {
    render(TaskTitle, { task: task({ archived: true }), api: { edit: vi.fn() } });
    expect(screen.queryByRole("button")).toBeNull();
  });

  it("opens the title in a focused field on a click and saves the trimmed text on Enter", async () => {
    const edit = vi.fn<TitleApi["edit"]>(async (id, title) => ({ id, title }));
    const onchange = vi.fn();
    render(TaskTitle, { task: task(), api: { edit }, onchange });
    await fireEvent.click(screen.getByRole("button", { name: "Old title" }));
    expect(field().value).toBe("Old title");
    expect(document.activeElement).toBe(field());
    await fireEvent.input(field(), { target: { value: "  New title  " } });
    await fireEvent.submit(screen.getByRole("form", { name: "Edit the title" }));
    expect(edit).toHaveBeenCalledWith(task().id, "New title");
    expect(onchange).toHaveBeenCalledWith({ id: task().id, title: "New title" });
    expect(screen.queryByRole("textbox")).toBeNull();
  });

  it("saves when the field loses focus", async () => {
    const edit = vi.fn<TitleApi["edit"]>(async (id, title) => ({ id, title }));
    render(TaskTitle, { task: task(), api: { edit } });
    await fireEvent.click(screen.getByRole("button", { name: "Old title" }));
    await fireEvent.input(field(), { target: { value: "Blurred" } });
    await fireEvent.blur(field());
    expect(edit).toHaveBeenCalledExactlyOnceWith(task().id, "Blurred");
  });

  it("puts the title back on Escape and writes nothing", async () => {
    const edit = vi.fn<TitleApi["edit"]>();
    render(TaskTitle, { task: task(), api: { edit } });
    await fireEvent.click(screen.getByRole("button", { name: "Old title" }));
    await fireEvent.input(field(), { target: { value: "Dropped" } });
    const input = field();
    await fireEvent.keyDown(input, { key: "Escape" });
    await fireEvent.blur(input);
    expect(screen.queryByRole("textbox")).toBeNull();
    expect(screen.getByRole("button").textContent).toBe("Old title");
    expect(edit).not.toHaveBeenCalled();
  });

  it("sends one write while one is in flight", async () => {
    const edit = vi.fn<TitleApi["edit"]>(() => new Promise(() => {}));
    render(TaskTitle, { task: task(), api: { edit } });
    await fireEvent.click(screen.getByRole("button", { name: "Old title" }));
    await fireEvent.input(field(), { target: { value: "New" } });
    const form = screen.getByRole("form", { name: "Edit the title" });
    await fireEvent.submit(form);
    await fireEvent.submit(form);
    await fireEvent.blur(field());
    expect(edit).toHaveBeenCalledExactlyOnceWith(task().id, "New");
  });

  it("writes nothing for a title left unchanged but its spaces", async () => {
    const edit = vi.fn<TitleApi["edit"]>();
    render(TaskTitle, { task: task(), api: { edit } });
    await fireEvent.click(screen.getByRole("button", { name: "Old title" }));
    await fireEvent.input(field(), { target: { value: " Old title " } });
    await fireEvent.submit(screen.getByRole("form", { name: "Edit the title" }));
    expect(edit).not.toHaveBeenCalled();
    expect(screen.queryByRole("textbox")).toBeNull();
  });

  it("refuses a blank title and keeps the field open", async () => {
    const edit = vi.fn<TitleApi["edit"]>();
    render(TaskTitle, { task: task(), api: { edit } });
    await fireEvent.click(screen.getByRole("button", { name: "Old title" }));
    await fireEvent.input(field(), { target: { value: "  " } });
    await fireEvent.submit(screen.getByRole("form", { name: "Edit the title" }));
    expect(edit).not.toHaveBeenCalled();
    expect(screen.getByRole("alert").textContent).toBe("A title is required.");
    expect(field().value).toBe("  ");
  });

  it("shows a failed write and keeps the text", async () => {
    const edit = vi.fn<TitleApi["edit"]>(async () => {
      throw new Error("the task is archived: it is read-only");
    });
    const onchange = vi.fn();
    render(TaskTitle, { task: task(), api: { edit }, onchange });
    await fireEvent.click(screen.getByRole("button", { name: "Old title" }));
    await fireEvent.input(field(), { target: { value: "New" } });
    await fireEvent.submit(screen.getByRole("form", { name: "Edit the title" }));
    await vi.waitFor(() =>
      expect(screen.getByRole("alert").textContent).toBe("Not saved: the task is archived: it is read-only"),
    );
    expect(field().value).toBe("New");
    expect(onchange).not.toHaveBeenCalled();
  });
  // jsdom does no layout: this checks the sizer's data-value binding,
  // which its ::after rule draws to set the field's width, not the width.
  it("binds the sizer's data-value to the text as it is typed", async () => {
    render(TaskTitle, { task: task(), api: { edit: vi.fn() } });
    await fireEvent.click(screen.getByRole("button", { name: "Old title" }));
    expect(field().className).toContain("title-field");
    expect(field().size).toBe(1);
    const sizer = field().parentElement as HTMLElement;
    expect(sizer.className).toContain("sizer");
    expect(sizer.dataset.value).toBe("Old title");
    await fireEvent.input(field(), { target: { value: "A much longer title" } });
    expect(sizer.dataset.value).toBe("A much longer title");
  });

  it("shows a problem in the form, after the sizer", async () => {
    render(TaskTitle, { task: task(), api: { edit: vi.fn() } });
    await fireEvent.click(screen.getByRole("button", { name: "Old title" }));
    await fireEvent.input(field(), { target: { value: "" } });
    await fireEvent.submit(screen.getByRole("form", { name: "Edit the title" }));
    const alert = screen.getByRole("alert");
    expect(alert.className).toContain("problem");
    expect(alert.previousElementSibling).toBe(field().parentElement);
    expect(alert.parentElement).toBe(screen.getByRole("form", { name: "Edit the title" }));
  });
});
