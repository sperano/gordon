// The i shortcut: from any other page to the inbox.
import { act, fireEvent, render, screen } from "@testing-library/svelte";
import { describe, expect, it, vi } from "vitest";
import App from "./App.svelte";
import type { Fetch } from "./lib/api";
import { OPTIONS } from "./lib/newtask.fixture";

const EMPTY = { waitingOnYou: [], awaitingApproval: [], readyToMerge: [], review: [], unreadChats: [], accounts: [] };
/** A web API answering the quick-add line's options. */
const fetchFn: Fetch = async () =>
  new Response(JSON.stringify({ data: { newTaskOptions: OPTIONS } }), {
    status: 200,
  });

function mount(pathname: string) {
  const go = vi.fn();
  render(App, {
    pathname,
    go,
    load: async () => EMPTY,
    loadLimits: async () => ({ accounts: [], github: [] }),
    loadProjects: async () => [],
    loadBuildsAvailable: async () => false,
    now: () => 0,
    fetchFn,
  });
  return go;
}

describe("App inbox shortcut", () => {
  it("names i on the Inbox link", () => {
    mount("/nowhere");
    const link = screen.getByRole("link", { name: "Inbox" });
    expect(link.getAttribute("aria-keyshortcuts")).toBe("i");
    expect(link.querySelector("kbd")?.textContent).toBe("i");
  });

  it.each(["/nowhere", "/settings", "/new"])(
    "goes to the inbox on i from %s",
    async (pathname) => {
      const go = mount(pathname);
      await fireEvent.keyDown(document.body, { key: "i" });
      expect(go).toHaveBeenCalledExactlyOnceWith("/");
    },
  );

  it("stays put on i at the inbox", async () => {
    const go = mount("/");
    await fireEvent.keyDown(document.body, { key: "i" });
    expect(go).not.toHaveBeenCalled();
  });

  it.each([{ ctrlKey: true }, { metaKey: true }, { altKey: true }])(
    "leaves i with %o to the browser",
    async (modifier) => {
      const go = mount("/nowhere");
      await fireEvent.keyDown(document.body, { key: "i", ...modifier });
      expect(go).not.toHaveBeenCalled();
    },
  );

  it("leaves i typed in a text field as text", async () => {
    const go = mount("/new");
    const title = await screen.findByRole("textbox", { name: "Title" });
    await fireEvent.keyDown(title, { key: "i" });
    expect(go).not.toHaveBeenCalled();
  });

  it("leaves i alone while the quick-add line is open", async () => {
    const go = mount("/nowhere");
    await fireEvent.keyDown(document.body, { key: "n" });
    await act(() => new Promise((r) => setTimeout(r, 0)));
    const line = screen.getByRole("textbox", { name: "Quick add" });
    await fireEvent.keyDown(line, { key: "i" });
    await fireEvent.keyDown(document.body, { key: "i" });
    expect(go).not.toHaveBeenCalled();
  });
});
