import { expect, test } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { mount, open } from "./tern-fixture";

test("a closed flow result stays readable and loses its controls when a command reuses the id", async () => {
  const { update, sent } = mount();
  const start = {
    verb: "o" as const,
    body: { id: "out", mode: "flow" as const, listen: false, font: "sans" },
  };
  await update(
    start,
    ...open("out", [
      { id: "act", k: "button", p: { text: "First task" } },
    ]).slice(1),
    { verb: "x", body: { id: "out" } },
  );
  await update(
    start,
    ...open("out", [
      { id: "text", k: "text", p: { text: "Second task" } },
    ]).slice(1),
  );
  await expect
    .element(page.getByRole("button", { name: "First task" }))
    .toBeDisabled();
  await expect.element(page.getByText("Second task")).toBeVisible();
  expect(sent).toEqual([]);
  await update();
  expect(document.body.textContent).not.toContain("First task");
});

test("scroll moves the targeted ANSI pane without replaying stale scroll on unrelated text updates", async () => {
  await page.viewport(768, 600);
  const { update, setVisible, sent } = mount();
  await update(
    ...open("run", [
      { id: "out", k: "ansi", p: { text: "line\n".repeat(200) } },
      { id: "title", k: "text" },
    ]),
  );
  const pane = document.querySelector<HTMLElement>(
    '[data-tern-id="out"] [data-scroll-area-viewport]',
  )!;
  await expect.poll(() => pane.scrollHeight).toBeGreaterThan(pane.clientHeight);
  await update({
    verb: "f",
    body: { sf: "run", s: 2, ops: [["scroll", "out", "page-down"]] },
  });
  await expect.poll(() => pane.scrollTop).toBeGreaterThan(0);
  // Read partway back up the output before switching sessions.
  pane.scrollTop = 100;
  await setVisible(false);
  expect(sent.at(-1)).toMatchObject({ ev: "visible", visible: false });
  const hidden = sent.length;
  await setVisible(true);
  await expect
    .poll(() => sent.slice(hidden).some((event) => event.visible === true))
    .toBe(true);
  const previous = pane.scrollTop;
  expect(Math.abs(previous - 100)).toBeLessThanOrEqual(1);
  await update({
    verb: "f",
    body: {
      sf: "run",
      s: 3,
      ops: [["text", "title", "append", "still running"]],
    },
  });
  expect(pane.scrollTop).toBe(previous);
  await update({
    verb: "f",
    body: { sf: "run", s: 4, ops: [["scroll", "out", "start"]] },
  });
  await expect.poll(() => pane.scrollTop).toBe(0);
});

test("closing a stream flushes the tail, and a settled block still accepts an edit", async () => {
  const { update } = mount();
  await update(
    ...open("chat", [
      { id: "answer", k: "md", p: { text: "first", stream: true } },
    ]),
  );
  await update({
    verb: "f",
    body: {
      sf: "chat",
      s: 2,
      ops: [
        ["text", "answer", "append", " suffix"],
        ["settle", "answer"],
      ],
    },
  });
  await expect.element(page.getByText("first suffix")).toBeVisible();
  await update({
    verb: "f",
    body: {
      sf: "chat",
      s: 3,
      ops: [
        ["text", "answer", "append", " updated"],
        ["set", "answer", { stream: false }],
      ],
    },
  });
  await expect.element(page.getByText("first suffix updated")).toBeVisible();
});

test("inline preferences reserve columns on wide panes and release them when dismissed", async () => {
  await page.viewport(1280, 720);
  const { update, sent } = mount();
  await update(
    ...open("prefs-panel", [
      { id: "chat", k: "text", p: { text: "Conversation" } },
    ]),
  );
  const transcript = document.querySelector<HTMLElement>(
    "[data-tern-content]",
  )!;
  const initialWidth = transcript.clientWidth;
  await update({
    verb: "f",
    body: {
      sf: "prefs-panel",
      s: 2,
      ops: [
        [
          "add",
          "layer",
          "prefs-panel",
          null,
          {
            id: "layer",
            k: "col",
            c: [{ id: "settings", k: "prefs", p: { title: "Preferences" } }],
          },
        ],
      ],
    },
  });
  await expect.poll(() => transcript.clientWidth).toBeLessThan(initialWidth);
  await expect
    .poll(() => sent.some((e) => e.ev === "resize" && Number(e.cols) < 80))
    .toBe(true);
  await update({
    verb: "f",
    body: { sf: "prefs-panel", s: 3, ops: [["del", "settings"]] },
  });
  await expect.poll(() => transcript.clientWidth).toBe(initialWidth);
});
