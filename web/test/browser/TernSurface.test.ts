import "../../src/styles.css";
import { afterEach, expect, test, vi } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { cleanup, render } from "vitest-browser-svelte/pure";
import { tick } from "svelte";
import TernSurface from "../../src/components/terminal/TernSurface.svelte";
import type {
  TernFrame,
  TernTransport,
} from "../../src/hooks/terminal/tern-transport.svelte";

afterEach(async () => {
  await cleanup();
});

function mount(writable = true) {
  let listener: ((frame: TernFrame) => void) | undefined;
  let revision = 0;
  const sent: Record<string, unknown>[] = [];
  const focusTerminal = vi.fn();
  const transport: TernTransport = {
    cols: 80,
    rows: 24,
    writable,
    subscribe(callback) {
      listener = callback;
      return () => {
        listener = undefined;
      };
    },
    send(_, event) {
      sent.push(event);
      return true;
    },
  };
  render(TernSurface, { transport, focusTerminal, visible: true });
  async function update(...messages: TernFrame["messages"]) {
    await tick();
    if (!listener) throw new Error("Tern surface detached");
    listener({
      generation: "1",
      revision: ++revision,
      kind: revision === 1 ? "snapshot" : "delta",
      messages,
    });
    await tick();
  }
  return { update, sent, focusTerminal };
}

function open(
  id: string,
  children: unknown[],
  screen = false,
): TernFrame["messages"] {
  return [
    { verb: "o", body: { id, mode: screen ? "screen" : "inline" } },
    {
      verb: "f",
      body: {
        sf: id,
        s: 1,
        ops: [["add", "main", id, null, { id: "main", k: "col", c: children }]],
      },
    },
  ];
}

test("a read-only observer renders progress without sending credits, resize or control input", async () => {
  const { update, sent, focusTerminal } = mount(false);
  await update(
    ...open("read", [
      { id: "editor", k: "editor", p: { placeholder: "Ask here" } },
      {
        id: "decision",
        k: "button",
        p: { text: "Allow now", actions: { click: "allow" } },
      },
    ]),
  );
  await expect
    .element(page.getByRole("button", { name: "Allow now" }))
    .toBeDisabled();
  await expect
    .element(page.getByRole("button", { name: "Ask here" }))
    .toBeDisabled();
  expect(focusTerminal).not.toHaveBeenCalled();
  expect(sent).toEqual([]);
});

test("tool details disclose the original command and output, and confirmed scopes travel only with the decision", async () => {
  const { update, sent } = mount();
  await update(
    ...open("tools", [
      {
        id: "run",
        k: "tool",
        p: {
          title: "Run shell",
          status: "ask",
          confirm: "scopes",
          command: "printf ok",
          key: "step",
          collapsed: true,
          ask: {
            text: "Proceed?",
            allow: "Run now",
            scopes: [
              { id: "once", label: "Once" },
              { id: "session", label: "Session" },
            ],
          },
        },
        c: [
          {
            id: "shell",
            k: "shell",
            p: {
              presentation: {
                rows: [
                  { detail: "printf ok", segments: [{ text: "print(ok)" }] },
                ],
              },
            },
          },
          { id: "out", k: "ansi", p: { text: "command output" } },
        ],
      },
    ]),
  );
  await expect.element(page.getByText("$ printf ok")).toBeVisible();
  expect(document.body.textContent).not.toContain("command output");
  await page.getByRole("button", { name: /Run shell/ }).click();
  await expect.element(page.getByText("command output")).toBeVisible();
  expect(sent).toContainEqual({
    ev: "toggle",
    sf: "tools",
    id: "run",
    collapsed: false,
    key: "step",
  });
  await page
    .getByRole("combobox", { name: "Proceed?" })
    .selectOptions("session");
  expect(sent.some((event) => event.ev === "action")).toBe(false);
  await page.getByRole("button", { name: "Run now" }).click();
  expect(sent.filter((event) => event.ev === "action")).toEqual([
    { ev: "action", sf: "tools", id: "run", act: "allow", value: "session" },
  ]);
});

test("live screen hides but does not replace an evolving inline transcript", async () => {
  const { update } = mount();
  await update(
    ...open("chat", [{ id: "text", k: "text", p: { text: "中文" } }]),
  );
  await update(
    ...open(
      "models",
      [{ id: "title", k: "text", p: { text: "Pick model" } }],
      true,
    ),
  );
  await expect.element(page.getByText("Pick model")).toBeVisible();
  expect(document.body.textContent).not.toContain("中文");
  await update(
    {
      verb: "f",
      body: { sf: "chat", s: 2, ops: [["text", "text", "append", "结果"]] },
    },
    { verb: "x", body: { id: "models" } },
  );
  await expect.element(page.getByText("中文结果")).toBeVisible();
  await update({ verb: "f", body: { sf: "chat", s: 3, ops: [["suspend"]] } });
  expect(document.querySelector("[data-tern-surface]")).toBeNull();
  await update({ verb: "f", body: { sf: "chat", s: 4, ops: [["resume"]] } });
  await expect.element(page.getByText("中文结果")).toBeVisible();
  await update();
  expect(document.querySelector("[data-tern-surface]")).toBeNull();
});

test("invalid subtree and split surrogate are rejected without losing later operations", async () => {
  const { update } = mount();
  await update(
    ...open("chat", [{ id: "message", k: "text", p: { text: "a𠮷b" } }]),
  );
  await update({
    verb: "f",
    body: {
      sf: "chat",
      s: 2,
      ops: [
        ["splice", "message", 2, 1, "broken"],
        [
          "add",
          "group",
          "main",
          null,
          {
            id: "group",
            k: "row",
            c: [
              { id: "new", k: "text", p: { text: "invalid" } },
              { id: "message", k: "text" },
            ],
          },
        ],
        ["move", "main", "message", null],
        [
          "add",
          "new",
          "main",
          null,
          { id: "new", k: "text", p: { text: "prefix" } },
        ],
        ["move", "new", "main", "message"],
        ["splice", "message", 3, 1, "end"],
      ],
    },
  });
  const main = document.querySelector('[data-tern-id="main"]');
  expect(main?.textContent?.replace(/\s/g, "")).toBe("prefixa𠮷end");
});

test("untrusted program markup, images, CSS and terminal controls cannot create active content", async () => {
  const { update } = mount();
  await update(
    ...open("safe", [
      {
        id: "markdown",
        k: "md",
        p: {
          text: '<img src="https://example.invalid/a" onerror="alert(1)">\n\n![remote](https://example.invalid/a) [run](javascript:alert)',
        },
      },
      {
        id: "image",
        k: "image",
        p: { src: "https://example.invalid/pixel", alt: "Preview blocked" },
      },
      { id: "rows", k: "rows", p: { lines: ["\u001b[32moutput\u001b[0m"] } },
      {
        id: "text",
        k: "text",
        p: { text: "x".repeat(1500), style: "position:fixed" },
      },
    ]),
  );
  const root = document.querySelector("[data-tern-surface]");
  expect(
    root?.querySelector(
      "img[src],iframe,script,a[href^='javascript:'],[style*='fixed']",
    ),
  ).toBeNull();
  expect(root?.textContent).toContain("Preview blocked");
  expect(root?.textContent).toContain("output");
  expect(document.documentElement.scrollWidth).toBeLessThanOrEqual(
    window.innerWidth,
  );
});

test("pointer selection reports the list id, explicit submit is separate, and kept content is read-only", async () => {
  const { update, sent } = mount();
  await update(
    ...open("question", [
      {
        id: "colors",
        k: "list",
        p: { selected: "blue" },
        c: [
          { id: "blue", k: "item", p: { label: [{ t: "Blue" }] } },
          { id: "green", k: "item", p: { label: [{ t: "Green" }] } },
        ],
      },
      {
        id: "submit",
        k: "button",
        p: { text: "Submit", actions: { click: "submit=answer" } },
      },
    ]),
  );
  await page.getByRole("button", { name: "Green" }).click();
  expect(sent).toContainEqual({
    ev: "select",
    sf: "question",
    id: "colors",
    item: "green",
  });
  expect(sent.some((event) => event.ev === "action")).toBe(false);
  const submit = page.getByRole("button", { name: "Submit" });
  await submit.click();
  expect(sent.filter((event) => event.ev === "action")).toEqual([
    {
      ev: "action",
      sf: "question",
      id: "submit",
      act: "submit",
      value: "answer",
    },
  ]);
  await update({ verb: "x", body: { id: "question" } });
  await expect.element(submit).toBeDisabled();
});

test("the picker respects grouped order and settings change only after explicit input", async () => {
  const { update, sent } = mount();
  await update(
    ...open("pick", [
      {
        id: "models",
        k: "picker",
        p: {
          title: "Models",
          items: [
            { id: "a", label: "Hidden model" },
            { id: "b", label: "Local model" },
          ],
          order: [{ group: "recent", label: "Recent" }, "b"],
          actions: [{ id: "assign", label: "Assign role" }],
        },
      },
    ]),
  );
  expect(document.body.textContent).not.toContain("Hidden model");
  await page.getByRole("button", { name: "Local model" }).click();
  expect(sent).toContainEqual({
    ev: "select",
    sf: "pick",
    id: "models",
    item: "b",
  });
  await update(
    ...open("settings", [
      {
        id: "prefs",
        k: "prefs",
        p: {
          title: "Settings",
          sections: [
            {
              title: "Display",
              rows: [
                {
                  id: "bar",
                  label: "Show status",
                  control: { k: "switch", on: false },
                },
              ],
            },
          ],
        },
      },
    ]),
  );
  expect(sent.some((event) => event.ev === "change")).toBe(false);
  await page.getByRole("switch", { name: "Show status" }).click();
  expect(sent.filter((event) => event.ev === "change")).toEqual([
    { ev: "change", sf: "settings", id: "prefs", item: "bar", value: true },
  ]);
});
