import { afterEach, expect, test } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { mount } from "./tern-fixture";

afterEach(async () => {
  await page.viewport(1024, 900);
});

const message = "Review the changes in " + "long-path/".repeat(12);
const queue = {
  id: "queue",
  k: "col",
  p: { role: "omp.queue" },
  c: [
    {
      id: "first",
      k: "row",
      p: { role: "omp.queue.item", title: "Steering" },
      c: [
        {
          id: "send-icon",
          k: "icon",
          p: { role: "omp.queue.icon.steering", name: "send" },
        },
        { id: "text", k: "text", p: { grow: 1, text: message } },
        {
          id: "edit",
          k: "row",
          p: {
            role: "omp.queue.edit",
            title: "Edit  ⌥↑",
            actions: { click: "queue.edit" },
          },
          c: [{ id: "edit-label", k: "text", p: { text: "Edit" } }],
        },
      ],
    },
    {
      id: "second",
      k: "row",
      p: { role: "omp.queue.item", title: "After yield" },
      c: [
        {
          id: "later",
          k: "text",
          p: { grow: 1, spans: [{ t: "Then publish", s: "strong" }] },
        },
      ],
    },
  ],
};

const interrupt = { title: "Stop  esc", actions: { click: "interrupt" } };
const working = {
  id: "working",
  k: "row",
  p: { role: "omp.working" },
  c: [
    { id: "spinner", k: "spinner" },
    { id: "time", k: "elapsed", p: { stopped: 1500 } },
    {
      id: "label",
      k: "shimmer",
      p: { role: "omp.working.label", text: "Reviewing" },
    },
    {
      id: "interrupt",
      k: "row",
      p: { role: "omp.working.stop", ...interrupt },
      c: [
        { id: "key", k: "kbd", p: { keys: ["escape"] } },
        { id: "verb", k: "text", p: { text: "Stop" } },
      ],
    },
  ],
};

async function dock(writable = true) {
  const session = mount(writable);
  const editor = {
    id: "composer",
    k: "col",
    p: { role: "omp.editor" },
    c: [
      { id: "input", k: "editor", p: { text: "draft" } },
      {
        id: "bar",
        k: "row",
        p: { role: "omp.composer.bar" },
        c: [
          {
            id: "stop",
            k: "text",
            p: { role: "omp.composer.stop", text: "Stop", ...interrupt },
          },
        ],
      },
    ],
  };
  const root = { id: "dock", k: "col", c: [queue, working, editor] };
  await session.update(
    { verb: "o", body: { id: "chat", mode: "inline" } },
    {
      verb: "f",
      body: { sf: "chat", s: 1, ops: [["add", "dock", "chat", null, root]] },
    },
  );
  return session;
}

test("queued drafts stay between work and input and expand without editing", async () => {
  await page.viewport(320, 568);
  const { sent, focusTerminal } = await dock();
  const preview = page.getByRole("button", { name: message });
  const edit = page.getByRole("button", { name: /Edit/ });
  const before = preview.element().getBoundingClientRect();
  const work = page.getByText("Reviewing").element().getBoundingClientRect();
  const next = page.getByText("Then publish").element().getBoundingClientRect();
  const draft = page.getByText("draft").element().getBoundingClientRect();
  expect(work.bottom).toBeLessThanOrEqual(before.top);
  expect(before.bottom).toBeLessThanOrEqual(next.top);
  expect(next.bottom).toBeLessThanOrEqual(draft.top);
  expect(edit.element().getBoundingClientRect().right).toBeLessThanOrEqual(320);
  await preview.click();
  expect(preview.element().getBoundingClientRect().height).toBeGreaterThan(
    before.height,
  );
  await preview.click();
  expect(sent.filter((event) => event.ev === "action")).toEqual([]);
  await edit.click();
  expect(sent).toContainEqual({
    sf: "chat",
    id: "edit",
    ev: "action",
    act: "queue.edit",
  });
  expect(focusTerminal).toHaveBeenCalledOnce();
});

test("the working interrupt returns when the toolbar offers Send instead", async () => {
  const { update, sent } = await dock();
  const stop = page.getByRole("button", { name: /^Stop/ });
  await stop.click();
  const send = {
    id: "send",
    k: "kbd",
    p: {
      role: "omp.composer.send",
      title: "Send",
      actions: { click: "submit" },
    },
  };
  await update({
    verb: "f",
    body: {
      sf: "chat",
      s: 2,
      ops: [
        ["del", "stop"],
        ["add", "send", "bar", null, send],
      ],
    },
  });
  await page.getByRole("button", { name: "Send" }).click();
  await stop.click();
  expect(sent.filter((event) => event.ev === "action")).toEqual([
    { sf: "chat", id: "stop", ev: "action", act: "interrupt" },
    { sf: "chat", id: "send", ev: "action", act: "submit" },
    { sf: "chat", id: "interrupt", ev: "action", act: "interrupt" },
  ]);
});

test("the working stop stays a compact icon when the toolbar has none", async () => {
  const { update, sent } = await dock();
  // A dialog folds the composer while the turn keeps running.
  await update({
    verb: "f",
    body: { sf: "chat", s: 2, ops: [["set", "composer", { folded: true }]] },
  });
  const stop = page.getByRole("button", { name: /^Stop/ });
  for (const width of [1024, 320]) {
    await page.viewport(width, 568);
    await expect.element(stop).toHaveAttribute("title", "Stop  esc");
    expect(stop.element().textContent?.trim()).toBe("");
  }
  await stop.click();

  // An open question replaces Stop with Skip; a retry offers Cancel.
  const skip = {
    id: "skip",
    k: "text",
    p: {
      role: "omp.composer.skip",
      text: "Skip & send",
      actions: { click: "submit" },
    },
  };
  await update({
    verb: "f",
    body: {
      sf: "chat",
      s: 3,
      ops: [
        ["set", "composer", { folded: false }],
        ["del", "stop"],
        ["add", "skip", "bar", null, skip],
        ["set", "interrupt", { title: "Cancel  esc" }],
        ["set", "verb", { text: "Cancel" }],
      ],
    },
  });
  await expect
    .element(page.getByRole("button", { name: "Skip & send" }))
    .toBeVisible();
  const cancel = page.getByRole("button", { name: /^Cancel/ });
  expect(cancel.element().textContent?.trim()).toBe("");
  await cancel.click();
  expect(sent.filter((event) => event.ev === "action")).toEqual([
    { sf: "chat", id: "interrupt", ev: "action", act: "interrupt" },
    { sf: "chat", id: "interrupt", ev: "action", act: "interrupt" },
  ]);
});

test("observers can still read the queue with a folded composer", async () => {
  const { update, focusTerminal } = await dock(false);
  await update({
    verb: "f",
    body: { sf: "chat", s: 2, ops: [["set", "composer", { folded: true }]] },
  });
  await expect
    .element(page.getByRole("button", { name: /Edit/ }))
    .toBeDisabled();
  await expect
    .element(page.getByRole("button", { name: /^Stop/ }))
    .toBeDisabled();
  const preview = page.getByRole("button", { name: message });
  await preview.click();
  await expect.element(preview).toHaveAttribute("aria-expanded", "true");
  expect(focusTerminal).not.toHaveBeenCalled();
});
