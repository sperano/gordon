import { describe, expect, it } from "vitest";
import { parseMarkdown } from "../run/lib/markdown";
import {
  attachmentImage,
  attachmentSources,
  insertImage,
  pendingImage,
  settleImage,
  uploadImage,
  withImages,
  withoutUpload,
} from "./descriptionimages";
import type { Attachment } from "./thread";

function attachment(
  id: string,
  uploadId: string | null,
  url: string | null,
): Attachment {
  return {
    id,
    vikunjaId: null,
    uploadId,
    fileName: "shot.png",
    contentType: "image/png",
    size: 3,
    createdAt: "2026-12-13T00:00:00Z",
    author: "eric",
    url,
    missing: url === null ? "not_found" : null,
  };
}

const SOURCES = attachmentSources([
  attachment("7", "41", "/api/attachments/7"),
  attachment("8", null, "/api/attachments/8"),
  attachment("9", "43", null),
]);

describe("image references", () => {
  it("names an upload and an attachment, the alt text without what would end it", () => {
    expect(uploadImage("image.png", "41")).toBe(
      "![image.png](/api/uploads/41)",
    );
    expect(attachmentImage("a [b]c\nd.png", "7")).toBe(
      "![a  b c d.png](/api/attachments/7)",
    );
  });

  it("inserts a reference on a paragraph of its own", () => {
    const ref = "![s](/api/uploads/1)";
    expect(insertImage("", 0, ref)).toBe(`${ref}\n\n`);
    expect(insertImage("before after", 6, ref)).toBe(
      `before\n\n${ref}\n\n after`,
    );
    expect(insertImage("line\n", 5, ref)).toBe(`line\n\n${ref}\n\n`);
    expect(insertImage("para\n\nnext", 6, ref)).toBe(`para\n\n${ref}\n\nnext`);
    expect(insertImage("para\nnext", 4, ref)).toBe(`para\n\n${ref}\n\nnext`);
    expect(insertImage("end", 99, ref)).toBe(`end\n\n${ref}\n\n`);
    expect(insertImage("start", -1, ref)).toBe(`${ref}\n\nstart`);
  });

  it("escapes the characters that would open inline Markdown, so the alt text keeps them", () => {
    const name = "a*b*_c_`d`~~e~~\\f.png";
    expect(uploadImage(name, "41")).toBe(
      "![a\\*b\\*\\_c\\_\\`d\\`\\~\\~e\\~\\~\\\\f.png](/api/uploads/41)",
    );
    const blocks = withImages(
      parseMarkdown(
        `Look ${attachmentImage(name, "7")} and ${attachmentImage("my_shot.png", "8")}`,
      ),
      SOURCES,
    );
    expect(blocks).toEqual([
      {
        type: "paragraph",
        children: [
          { type: "text", text: "Look " },
          { type: "image", src: "/api/attachments/7", alt: name },
          { type: "text", text: " and " },
          { type: "image", src: "/api/attachments/8", alt: "my_shot.png" },
        ],
      },
    ]);
  });

  it("leaves the blank lines away from a removed upload as they are", () => {
    const text = `a\n\n\n\nb\n\n${uploadImage("x.png", "41")}\n\n\nc`;
    expect(withoutUpload(text, "41")).toBe("a\n\n\n\nb\n\n\nc");
    expect(withoutUpload(`${uploadImage("x.png", "41")}\n\nrest`, "41")).toBe(
      "rest",
    );
    expect(
      withoutUpload(`text\n\n${uploadImage("x.png", "41")}\n\n`, "41"),
    ).toBe("text");
    const two = `a\n\n${uploadImage("x.png", "41")}\n\n${uploadImage("y.png", "41")}\n\nb`;
    expect(withoutUpload(two, "41")).toBe("a\n\nb");
    expect(withoutUpload(`see ${uploadImage("x.png", "41")} now`, "41")).toBe(
      "see  now",
    );
  });

  it("replaces a placeholder with its reference, or takes it out, and leaves text without it alone", () => {
    const slot = pendingImage("a*b.png", 3);
    expect(slot).toBe("![Uploading a\\*b.png…](#pasting-3)");
    const text = insertImage("before after", 6, slot);
    const ref = uploadImage("a.png", "41");
    expect(settleImage(text, slot, ref)).toBe(`before\n\n${ref}\n\n after`);
    expect(settleImage(text, slot, "")).toBe("before\n\n after");
    expect(settleImage("edited", slot, ref)).toBe("edited");
  });

  it("takes only the removed upload out of the text, with its blank lines", () => {
    const text = `Look:\n\n${uploadImage("a.png", "41")}\n\n${uploadImage("b.png", "410")}\n\nDone`;
    expect(withoutUpload(text, "41")).toBe(
      `Look:\n\n${uploadImage("b.png", "410")}\n\nDone`,
    );
    expect(withoutUpload("![x](/api/attachments/41)", "41")).toBe(
      "![x](/api/attachments/41)",
    );
  });
});

describe("attachmentSources", () => {
  it("serves a stored attachment by its address and its upload, and nothing else", () => {
    expect(SOURCES("/api/attachments/7")).toBe("/api/attachments/7");
    expect(SOURCES("/api/uploads/41")).toBe("/api/attachments/7");
    expect(SOURCES("/api/attachments/8")).toBe("/api/attachments/8");
    expect(SOURCES("/api/attachments/9")).toBeNull();
    expect(SOURCES("/api/uploads/43")).toBeNull();
    expect(SOURCES("/api/uploads/42")).toBeNull();
  });
});

describe("withImages", () => {
  it("makes each served reference an image and keeps the text around it", () => {
    const blocks = withImages(
      parseMarkdown(
        "See ![shot](/api/uploads/41) and ![gone](/api/uploads/42).",
      ),
      SOURCES,
    );
    expect(blocks).toEqual([
      {
        type: "paragraph",
        children: [
          { type: "text", text: "See " },
          { type: "image", src: "/api/attachments/7", alt: "shot" },
          { type: "text", text: " and ![gone](/api/uploads/42)." },
        ],
      },
    ]);
  });

  it("finds references in headings, quotes, lists, tables and emphasis", () => {
    const image = { type: "image", src: "/api/attachments/8", alt: "i" };
    const ref = "![i](/api/attachments/8)";
    const blocks = withImages(
      parseMarkdown(
        `# ${ref}\n\n> ${ref}\n\n- ${ref}\n\n| h |\n| - |\n| ${ref} |\n\n**${ref}**`,
      ),
      SOURCES,
    );
    expect(blocks).toEqual([
      { type: "heading", level: 1, children: [image] },
      { type: "quote", children: [{ type: "paragraph", children: [image] }] },
      {
        type: "list",
        ordered: false,
        start: 1,
        items: [[{ type: "paragraph", children: [image] }]],
      },
      {
        type: "table",
        header: [[{ type: "text", text: "h" }]],
        rows: [[[image]]],
      },
      { type: "paragraph", children: [{ type: "strong", children: [image] }] },
    ]);
  });

  it("leaves code and an image of another address as they are", () => {
    const text =
      "`![i](/api/attachments/8)`\n\n![i](https://example.com/a.png)\n\n```\n![i](/api/attachments/8)\n```";
    expect(withImages(parseMarkdown(text), SOURCES)).toEqual(
      parseMarkdown(text),
    );
  });
});
