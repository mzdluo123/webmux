import { expect, test } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { tick } from "svelte";
import { mount, open } from "./tern-fixture";
import { surfaceSheet } from "../../src/components/terminal/tern-styles";
import {
  sourceRange,
  documentRuns,
} from "../../src/components/terminal/tern-doc";

function el(
  id: string,
  tag: string,
  props: Record<string, unknown> = {},
  c: unknown[] = [],
): unknown {
  return { id, k: "el", p: { tag, ...props }, c };
}

test("labels and radio groups submit current local form values, not nested or disabled controls", async () => {
  const { update, sent } = mount();
  const radio = { type: "radio", name: "size" };
  const box = { type: "checkbox", name: "tags" };
  await update(
    ...open("controls", [
      el("form", "form", {}, [
        el("small", "input", { ...radio, value: "small", checked: true }),
        el("large-label", "label", { text: "Large" }, [
          el("large", "input", { ...radio, value: "large" }),
        ]),
        el("fast", "input", { ...box, value: "fast", checked: true }),
        el("more", "input", { ...box, value: "more", aria: "More" }),
        el("ignored", "input", { ...box, disabled: true, checked: true }),
        el("nested", "form", {}, [
          el("other", "input", { ...radio, checked: true, value: "other" }),
        ]),
        el("submit", "button", { text: "Apply", actions: { click: "submit" } }),
      ]),
    ]),
  );
  await page.getByText("Large").click();
  await page.getByRole("radio", { name: "Large" }).click();
  await page.getByRole("checkbox", { name: "More" }).click();
  expect(sent.filter((e) => e.ev === "change")).toEqual([
    {
      ev: "change",
      id: "large",
      sf: "controls",
      name: "size",
      value: "large",
      checked: true,
      values: { size: "large", tags: ["fast"] },
    },
    {
      ev: "change",
      id: "more",
      sf: "controls",
      name: "tags",
      value: "more",
      checked: true,
      values: { size: "large", tags: ["fast", "more"] },
    },
  ]);
  await update({
    verb: "f",
    body: {
      sf: "controls",
      s: 2,
      ops: [["set", "more", { title: "Changed" }]],
    },
  });
  await page.getByRole("button", { name: "Apply" }).click();
  expect(sent).toContainEqual({
    ev: "action",
    id: "submit",
    sf: "controls",
    act: "submit",
    values: { size: "large", tags: ["fast", "more"] },
  });
});

test("unknown el tags and attrs stay inert, nested native table elements remain direct children", async () => {
  const { update } = mount();
  await update(
    ...open("safe", [
      el("bad", "iframe", {
        text: "<img src=x>",
        class: "fixed sf-card",
        attrs: {
          src: "https://example.org/",
          style: "position:fixed",
          onclick: "alert()",
          "data-tern-region": true,
        },
      }),
      el("table", "table", {}, [
        el("body", "tbody", {}, [
          el("row", "tr", {}, [
            el("cell", "td", { attrs: { colspan: 2 }, text: "OK" }),
          ]),
        ]),
      ]),
    ]),
  );
  const bad = document.querySelector("[data-tern-id=bad]")!;
  expect(bad.tagName).toBe("DIV");
  expect(bad.textContent).toBe("<img src=x>");
  expect(
    bad.matches("[src],[onclick],[data-tern-region],.fixed,.sf-card"),
  ).toBe(false);
  expect(getComputedStyle(bad).position).not.toBe("fixed");
  expect(
    document.querySelector('table > tbody > tr > td[colspan="2"]')?.textContent,
  ).toBe("OK");
});

test("a sheet cannot select a sibling surface, escape via selector lists, load URLs, or set fixed positioning through a variable", async () => {
  const { update } = mount();
  await update(
    ...open("scope", [el("target", "p", { class: "title", text: "Styled" })]),
  );
  const target = document.querySelector<HTMLElement>("[data-tern-id=target]")!;
  const scope =
    target.closest<HTMLElement>("[data-tern-styles]")!.dataset.ternStyles!;
  const outside = document.createElement("p");
  outside.dataset.ternClass = "title";
  document.body.append(outside);
  const { sheet, msg } = surfaceSheet(
    String.raw`
    @import 'https://example.org/';
    .title, body, p { --bad:fixed;position:var(--bad);background-image:u\72l('https://example.org/');letter-spacing:7px }
    @media (max-width: 10000px) { :is(.title,.other) { color: rgb(1, 2, 3) } }
    @keyframes pulse { from { position:fixed } to {opacity:.2} }
    .title { animation-name:pulse; & + p { position:fixed } }
  `,
    scope,
    1,
  );
  document.adoptedStyleSheets.push(sheet);
  try {
    expect(msg).toContain("unsupported at-rule");
    expect(msg).toContain("unsupported position");
    expect(getComputedStyle(target).letterSpacing).toBe("7px");
    expect(getComputedStyle(target).color).toBe("rgb(1, 2, 3)");
    expect(getComputedStyle(target).animationName).not.toBe("pulse");
    expect(getComputedStyle(target).position).not.toBe("fixed");
    expect(getComputedStyle(target).backgroundImage).toBe("none");
    expect(getComputedStyle(outside).letterSpacing).not.toBe("7px");
  } finally {
    outside.remove();
    document.adoptedStyleSheets = document.adoptedStyleSheets.filter(
      (other) => other !== sheet,
    );
  }
});

test("a selection in repeated formatted prose uses the second UTF-16 source offset and Escape flushes edits first", async () => {
  const { update, sent } = mount();
  const text = "𐐀 **twice**\n\nTry **twice**";
  await update(
    ...open("review", [
      { id: "plan", k: "doc", p: { text, edit: true, comment: true } },
    ]),
  );
  const preview = document.querySelector<HTMLElement>("[role=document]")!;
  const range = new Range();
  range.selectNodeContents(preview.querySelectorAll("strong")[1]!);
  expect(sourceRange(documentRuns(preview, text), range)).toEqual({
    at: text.lastIndexOf("twice"),
    end: text.length - 2,
  });
  preview.dispatchEvent(new MouseEvent("dblclick", { bubbles: true }));
  await tick();
  const input = page.getByRole("textbox");
  await input.fill("Changed");
  input
    .element()
    .dispatchEvent(
      new KeyboardEvent("keydown", { key: "Escape", bubbles: true }),
    );
  await tick();
  expect(sent.filter((e) => e.ev === "editing" || e.ev === "change")).toEqual([
    { ev: "editing", sf: "review", id: "plan", on: true },
    { ev: "change", sf: "review", id: "plan", text: "Changed" },
    { ev: "editing", sf: "review", id: "plan", on: false },
  ]);
});
