import { act, fireEvent, render, screen } from "@testing-library/svelte";
import { describe, expect, it, vi } from "vitest";
import { ApiError } from "./api";
import type { AttachApi } from "./attachments";
import TaskDescription from "./TaskDescription.svelte";
import type { Attachment } from "./thread";
import {
  MAX_ATTACHMENTS,
  MAX_UPLOAD_BYTES,
  type UploadReceipt,
} from "./uploads";

function stored(
  id: string,
  uploadId: string | null,
  fileName = "shot.png",
): Attachment {
  return {
    id,
    
    uploadId,
    fileName,
    contentType: "image/png",
    size: 3,
    createdAt: "2026-12-13T00:00:00Z",
    author: "eric",
    url: `/api/attachments/${id}`,
    missing: null,
  };
}

function region(): HTMLElement {
  return screen.getByRole("region", { name: "Idea" });
}

function editor(): HTMLTextAreaElement {
  return screen.getByRole("textbox", {
    name: "Description (Markdown)",
  }) as HTMLTextAreaElement;
}

function file(name: string, type = "image/png", size = 3): File {
  return new File(["x".repeat(size)], name, { type });
}

/** An API storing uploads 41, 42, ... and attaching upload n as attachment n + 100, named as uploaded (upload n when another stored it). */
function fakeAttach(): AttachApi & {
  upload: ReturnType<typeof vi.fn>;
  attach: ReturnType<typeof vi.fn>;
} {
  let n = 41;
  const names = new Map<string, string>();
  return {
    upload: vi.fn(async (f: File): Promise<UploadReceipt> => {
      const id = `${n++}`;
      names.set(id, f.name);
      return { id, fileName: f.name, size: f.size };
    }),
    attach: vi.fn(async (_task: string, uploads: string[]) =>
      uploads.map((u) =>
        stored(`${Number(u) + 100}`, u, names.get(u) ?? `upload ${u}`),
      ),
    ),
  };
}

async function openWith(
  api: AttachApi,
  description = "Look",
  onattached = vi.fn(),
) {
  const onsave = vi.fn(async () => {});
  render(TaskDescription, {
    description,
    format: "MARKDOWN",
    onsave,
    paste: { task: "5", api, attached: [], onattached },
  });
  await fireEvent.click(
    screen.getByRole("button", { name: "Edit description" }),
  );
  return { onsave, onattached };
}

async function pasteInto(at: number, ...files: File[]): Promise<boolean> {
  editor().setSelectionRange(at, at);
  const pasted = await fireEvent.paste(editor(), { clipboardData: { files } });
  await act(() => Promise.resolve());
  return pasted;
}

describe("TaskDescription images", () => {
  it("shows the attached images a Markdown description names, by attachment or upload", () => {
    render(TaskDescription, {
      description:
        "A ![first](/api/uploads/41) B ![second](/api/attachments/8) C ![gone](/api/uploads/42)",
      format: "MARKDOWN",
      attachments: [stored("7", "41"), stored("8", null)],
    });
    const images = [...region().querySelectorAll("img")].map((i) => [
      i.getAttribute("src"),
      i.alt,
    ]);
    expect(images).toEqual([
      ["/api/attachments/7", "first"],
      ["/api/attachments/8", "second"],
    ]);
    expect(region().textContent).toContain("C ![gone](/api/uploads/42)");
  });

  it("shows the attached images an HTML description names, by attachment or upload", () => {
    render(TaskDescription, {
      description:
        '<p>A <img src="/api/uploads/41" alt="first"> B <img src="/api/attachments/8" alt="second"> C <img src="/api/uploads/42" alt="gone"></p>',
      format: "HTML",
      attachments: [stored("7", "41"), stored("8", null)],
    });
    const images = [...region().querySelectorAll("img")].map((i) => [
      i.getAttribute("src"),
      i.alt,
    ]);
    expect(images).toEqual([
      ["/api/attachments/7", "first"],
      ["/api/attachments/8", "second"],
    ]);
    expect(region().textContent).toContain("C [gone]");
  });

  it("attaches a pasted screenshot at once and names it where it was pasted", async () => {
    const api = fakeAttach();
    const { onsave, onattached } = await openWith(api);
    expect(await pasteInto(4, file("image.png"))).toBe(false);
    await vi.waitFor(() =>
      expect(editor().value).toBe(
        "Look\n\n![image.png](/api/attachments/141)\n\n",
      ),
    );
    expect(api.attach).toHaveBeenCalledWith("5", ["41"]);
    expect(onattached).toHaveBeenCalledTimes(1);
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(onsave).toHaveBeenCalledWith(
      "Look\n\n![image.png](/api/attachments/141)\n\n",
    );
  });

  it("names each of several pasted images in order", async () => {
    const api = fakeAttach();
    await openWith(api, "ab");
    await pasteInto(1, file("one.png"), file("two.png"));
    await vi.waitFor(() =>
      expect(editor().value).toBe(
        "a\n\n![one.png](/api/attachments/141)\n\n![two.png](/api/attachments/142)\n\nb",
      ),
    );
  });

  it("attaches a pasted file that is no image without naming it", async () => {
    const api = fakeAttach();
    const { onattached } = await openWith(api);
    await pasteInto(4, file("notes.txt", "text/plain"));
    await vi.waitFor(() => expect(onattached).toHaveBeenCalledTimes(1));
    expect(editor().value).toBe("Look");
  });

  it("says why a pasted file was refused or not attached", async () => {
    const api = fakeAttach();
    api.upload.mockRejectedValueOnce(new ApiError("request body too large"));
    const { onattached } = await openWith(api);
    await pasteInto(4, file("bad.png"));
    await vi.waitFor(() =>
      expect(screen.getByRole("alert").textContent).toBe(
        "Could not attach bad.png: request body too large",
      ),
    );
    expect(onattached).not.toHaveBeenCalled();
    expect(editor().value).toBe("Look");
    await pasteInto(4, file("big.png", "image/png", MAX_UPLOAD_BYTES + 1));
    expect(screen.getByRole("alert").textContent).toBe(
      "big.png is over 10 MiB",
    );
    expect(api.upload).toHaveBeenCalledTimes(1);
  });

  it("reads the attachments again when an attach failed after the upload", async () => {
    const api = fakeAttach();
    api.attach.mockRejectedValueOnce(new ApiError("Gordon is unreachable"));
    const { onattached } = await openWith(api);
    await pasteInto(4, file("lost.png"));
    await vi.waitFor(() =>
      expect(screen.getByRole("alert").textContent).toBe(
        "Could not attach lost.png: Gordon is unreachable",
      ),
    );
    expect(onattached).toHaveBeenCalledTimes(1);
    expect(editor().value).toBe("Look");
  });

  it("takes the placeholder out when the attach answers with no attachment", async () => {
    const api = fakeAttach();
    api.attach.mockResolvedValueOnce([]);
    const { onattached } = await openWith(api);
    await pasteInto(4, file("none.png"));
    await vi.waitFor(() => expect(onattached).toHaveBeenCalledTimes(1));
    expect(editor().value).toBe("Look");
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("saves nothing while a pasted file is being attached", async () => {
    let finish: (r: UploadReceipt) => void = () => {};
    const api = fakeAttach();
    api.upload.mockImplementationOnce(
      () => new Promise<UploadReceipt>((r) => (finish = r)),
    );
    const { onsave } = await openWith(api);
    await pasteInto(4, file("slow.png"));
    expect(screen.getByText(/Attaching…/)).toBeTruthy();
    await fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(screen.getByRole("alert").textContent).toBe(
      "Wait for the pasted files to be attached.",
    );
    expect(onsave).not.toHaveBeenCalled();
    finish({ id: "50", fileName: "slow.png", size: 3 });
    await vi.waitFor(() =>
      expect(editor().value).toBe(
        "Look\n\n![upload 50](/api/attachments/150)\n\n",
      ),
    );
  });

  it("keeps a pasted image in its place while the text is edited during the attach", async () => {
    let finish: (r: UploadReceipt) => void = () => {};
    const api = fakeAttach();
    api.upload.mockImplementationOnce(
      () => new Promise<UploadReceipt>((r) => (finish = r)),
    );
    await openWith(api, "ab");
    await pasteInto(1, file("slow.png"));
    expect(editor().value).toBe("a\n\n![Uploading slow.png…](#pasting-0)\n\nb");
    await fireEvent.input(editor(), {
      target: { value: `typed ${editor().value} more` },
    });
    finish({ id: "50", fileName: "slow.png", size: 3 });
    await vi.waitFor(() =>
      expect(editor().value).toBe(
        "typed a\n\n![upload 50](/api/attachments/150)\n\nb more",
      ),
    );
  });

  it("names nothing in a reopened editor when Cancel closed it during the attach", async () => {
    let finish: (r: UploadReceipt) => void = () => {};
    const api = fakeAttach();
    api.upload.mockImplementationOnce(
      () => new Promise<UploadReceipt>((r) => (finish = r)),
    );
    const { onattached } = await openWith(api);
    await pasteInto(4, file("slow.png"));
    await fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await fireEvent.click(
      screen.getByRole("button", { name: "Edit description" }),
    );
    finish({ id: "50", fileName: "slow.png", size: 3 });
    await vi.waitFor(() => expect(onattached).toHaveBeenCalledTimes(1));
    expect(editor().value).toBe("Look");
  });

  it("refuses the pasted files past the task attachment limit", async () => {
    const api = fakeAttach();
    const held = Array.from({ length: MAX_ATTACHMENTS - 1 }, (_, i) =>
      stored(`${i + 1}`, null),
    );
    render(TaskDescription, {
      description: "Look",
      format: "MARKDOWN",
      attachments: held,
      onsave: vi.fn(async () => {}),
      paste: { task: "5", api, attached: held.map((a) => a.id) },
    });
    await fireEvent.click(
      screen.getByRole("button", { name: "Edit description" }),
    );
    await pasteInto(4, file("one.png"), file("two.png"));
    expect(screen.getByRole("alert").textContent).toBe(
      `two.png: a task takes at most ${MAX_ATTACHMENTS} attachments`,
    );
    await vi.waitFor(() =>
      expect(editor().value).toBe(
        "Look\n\n![one.png](/api/attachments/141)\n\n",
      ),
    );
    expect(api.upload).toHaveBeenCalledTimes(1);
  });

  it("counts the pasted files still being attached toward the limit", async () => {
    let finish: (r: UploadReceipt) => void = () => {};
    const api = fakeAttach();
    api.upload.mockImplementationOnce(
      () => new Promise<UploadReceipt>((r) => (finish = r)),
    );
    const held = Array.from({ length: MAX_ATTACHMENTS - 1 }, (_, i) =>
      stored(`${i + 1}`, null),
    );
    render(TaskDescription, {
      description: "Look",
      format: "MARKDOWN",
      attachments: held,
      onsave: vi.fn(async () => {}),
      paste: { task: "5", api, attached: held.map((a) => a.id) },
    });
    await fireEvent.click(
      screen.getByRole("button", { name: "Edit description" }),
    );
    await pasteInto(4, file("slow.png"));
    await pasteInto(4, file("two.png"));
    expect(screen.getByRole("alert").textContent).toBe(
      `two.png: a task takes at most ${MAX_ATTACHMENTS} attachments`,
    );
    finish({ id: "50", fileName: "slow.png", size: 3 });
    await vi.waitFor(() =>
      expect(editor().value).toBe(
        "Look\n\n![upload 50](/api/attachments/150)\n\n",
      ),
    );
    expect(api.upload).toHaveBeenCalledTimes(1);
  });

  it("forgets a pasted file listed by one read of the attachments once a later read drops it", async () => {
    const api = fakeAttach();
    const held = Array.from({ length: MAX_ATTACHMENTS - 1 }, (_, i) =>
      stored(`${i + 1}`, null),
    );
    const props = {
      description: "Look",
      format: "MARKDOWN" as const,
      attachments: held,
      onsave: vi.fn(async () => {}),
      paste: { task: "5", api, attached: held.map((a) => a.id) },
    };
    const { rerender } = render(TaskDescription, props);
    await fireEvent.click(
      screen.getByRole("button", { name: "Edit description" }),
    );
    await pasteInto(4, file("one.txt", "text/plain"));
    await vi.waitFor(() => expect(api.attach.mock.calls).toEqual([["5", ["41"]]]));
    const listed = [...held, stored("141", "41")];
    await rerender({
      ...props,
      attachments: listed,
      paste: { task: "5", api, attached: listed.map((a) => a.id) },
    });
    await rerender({
      ...props,
      paste: { task: "5", api, attached: held.map((a) => a.id) },
    });
    await pasteInto(4, file("two.txt", "text/plain"));
    await vi.waitFor(() =>
      expect(api.attach.mock.calls).toEqual([["5", ["41"]], ["5", ["42"]]]),
    );
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("leaves a paste alone without an attach API", async () => {
    render(TaskDescription, {
      description: "x",
      format: "MARKDOWN",
      onsave: vi.fn(async () => {}),
    });
    await fireEvent.click(
      screen.getByRole("button", { name: "Edit description" }),
    );
    expect(
      screen.getByText(
        "Markdown. Saved in Gordon.",
      ),
    ).toBeTruthy();
    expect(await pasteInto(1, file("image.png"))).toBe(true);
  });
});
