import { expect, test } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { mount, open } from "./tern-fixture";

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

test("work folds keep five steps, tuck in notes and leading thoughts, and leave the answer outside", async () => {
  const { update, sent } = mount(false);
  await update(
    ...open("history", [
      ...Array.from({ length: 5 }, (_, index) => ({
        id: `tool${index}`,
        k: "tool",
        p: {
          status: "done",
          intent: `Inspect ${index}`,
          at: 1000 + index * 100,
          took: 50,
          collapsed: true,
        },
        c: [{ id: `out${index}`, k: "text", p: { text: `Result ${index}` } }],
      })),
      {
        id: "note",
        k: "text",
        p: { chatPart: "notice", text: "Applied rule" },
      },
      {
        id: "answer",
        k: "col",
        p: { chatPart: "reply", at: 3000 },
        c: [
          {
            id: "thought",
            k: "section",
            p: { chatPart: "thought", head: "Reasoning", took: 500 },
            c: [{ id: "body", k: "md", p: { text: "Thinking detail" } }],
          },
          { id: "text", k: "md", p: { text: "All clear" } },
        ],
      },
    ]),
  );
  const head = page.getByText("处理用时 2.5s");
  await expect.element(page.getByText("Inspect 0")).not.toBeInTheDocument();
  await expect.element(page.getByText("Inspect 1")).toBeVisible();
  await expect.element(page.getByText("All clear")).toBeVisible();
  await expect
    .element(page.getByText("Thinking detail"))
    .not.toBeInTheDocument();
  await head.click();
  await page.getByText("Inspect 0").click();
  await expect.element(page.getByText("Result 0")).toBeVisible();
  await page.getByText("Inspect 4").click();
  await expect.element(page.getByText("Applied rule")).toBeVisible();
  await page.getByText("思考用时 500ms").click();
  await expect.element(page.getByText("Thinking detail")).toBeVisible();
  await head.click();
  await expect.element(page.getByText("Result 0")).not.toBeInTheDocument();
  expect(sent).toEqual([]);
});

test("a lone tool folds on the next prompt, not when its done flag arrives", async () => {
  const { update } = mount();
  await update(
    ...open("one", [
      {
        id: "tool",
        k: "tool",
        p: { title: "Check", status: "done" },
        c: [{ id: "out", k: "text", p: { text: "Command output" } }],
      },
    ]),
  );
  await expect.element(page.getByText("Command output")).toBeVisible();
  await update({
    verb: "f",
    body: {
      sf: "one",
      s: 2,
      ops: [
        [
          "add",
          "prompt",
          "main",
          null,
          {
            id: "prompt",
            k: "text",
            p: { chatPart: "prompt", text: "Next task" },
          },
        ],
      ],
    },
  });
  await expect
    .element(page.getByText("Command output"))
    .not.toBeInTheDocument();
  await page.getByText("Check").click();
  await expect.element(page.getByText("Command output")).toBeVisible();
});

test("streamed output follows the tail until the reader scrolls back", async () => {
  const { update } = mount();
  const text = "output line\n".repeat(80);
  await update(
    ...open("stream", [{ id: "out", k: "ansi", p: { text, follow: true } }]),
  );
  const pane = document.querySelector<HTMLElement>(
    '[data-tern-id="out"] [data-scroll-area-viewport]',
  );
  if (!pane) throw new Error("Missing output viewport");
  await expect.poll(() => pane.scrollTop).toBeGreaterThan(0);
  const scrolled = Promise.withResolvers<Event>();
  pane.addEventListener("scroll", scrolled.resolve, { once: true });
  pane.scrollTop = 40;
  await scrolled.promise;
  const height = pane.scrollHeight;
  await update({
    verb: "f",
    body: {
      sf: "stream",
      s: 2,
      ops: [["set", "out", { text: `${text}new line` }]],
    },
  });
  const painted = Promise.withResolvers<number>();
  requestAnimationFrame(() => requestAnimationFrame(painted.resolve));
  await painted.promise;
  expect(pane.scrollHeight).toBeGreaterThan(height);
  expect(pane.scrollTop).toBe(40);
});

test.each(["diff", "ansi", "shell"])(
  "live %s follows new lines, pauses on scrollback and resumes at the bottom",
  async (kind) => {
    const { update } = mount();
    const props = (lines: number) => {
      const text = "+new line\n".repeat(lines);
      if (kind === "diff")
        return { stream: true, hunks: [{ lines: text.split("\n") }] };
      if (kind === "ansi") return { text, follow: true };
      return { presentation: { running: true, output: text } };
    };
    await update(...open("live", [{ id: "output", k: kind, p: props(80) }]));
    const pane = document
      .querySelectorAll<HTMLElement>(
        '[data-tern-id="output"] [data-scroll-area-viewport]',
      )
      .item(kind === "shell" ? 1 : 0);
    const gap = () => pane.scrollHeight - pane.clientHeight - pane.scrollTop;
    const append = async (s: number) => {
      const height = pane.scrollHeight;
      await update({
        verb: "f",
        body: { sf: "live", s, ops: [["set", "output", props(80 + s)]] },
      });
      await expect.poll(() => pane.scrollHeight).toBeGreaterThan(height);
      const painted = Promise.withResolvers<number>();
      requestAnimationFrame(() => requestAnimationFrame(painted.resolve));
      await painted.promise;
    };
    await expect.poll(() => pane.scrollTop).toBeGreaterThan(0);
    await append(2);
    expect(gap()).toBeLessThanOrEqual(1);
    pane.scrollTop -= 5;
    const position = pane.scrollTop;
    await append(3);
    expect(pane.scrollTop).toBe(position);
    const resumed = Promise.withResolvers<Event>();
    pane.addEventListener("scroll", resumed.resolve, { once: true });
    pane.scrollTop = pane.scrollHeight;
    await resumed.promise;
    await append(4);
    expect(gap()).toBeLessThanOrEqual(1);
  },
);

test("static diffs and non-following output stay at the start of a running tool", async () => {
  const { update } = mount();
  const text = "+line\n".repeat(80);
  await update(
    ...open("static", [
      {
        id: "tool",
        k: "tool",
        p: { status: "running", preview: "children" },
        c: [
          { id: "patch", k: "diff", p: { text, stream: false } },
          { id: "log", k: "ansi", p: { text } },
        ],
      },
    ]),
  );
  for (const id of ["patch", "log"]) {
    const panel = document.querySelector(`[data-tern-id="${id}"]`);
    await expect
      .poll(() => panel?.querySelector("[data-slot=scroll-area-thumb]"))
      .toBeTruthy();
    expect(panel?.querySelector("[data-scroll-area-viewport]")?.scrollTop).toBe(
      0,
    );
  }
});

test("a shell trace moves the current fragment, keeps mixed outcomes and follows the executing row", async () => {
  const { update } = mount();
  const first = {
    id: "chain",
    state: "running",
    active: true,
    segments: [
      { text: "false", style: "cmd", state: "fail" },
      { text: " || ", style: "op" },
      { text: "sleep 2", active: true, state: "running" },
    ],
  };
  const waiting = Array.from({ length: 30 }, (_, i) => ({
    id: `later-${i}`,
    state: "pending",
    segments: [{ text: `echo ${i}` }],
  }));
  const last = {
    id: "last",
    state: "pending",
    segments: [{ text: "printf done" }],
  };
  await update(
    ...open("trace", [
      {
        id: "shell",
        k: "shell",
        p: {
          presentation: {
            running: true,
            rows: [first, ...waiting, last],
            timeline: { elapsedNs: 250000000 },
          },
        },
      },
    ]),
  );
  expect(
    document.querySelector('[aria-current="step"] mark')?.textContent,
  ).toBe("sleep 2");
  await expect.element(page.getByText("250ms")).toBeVisible();

  await update({
    verb: "f",
    body: {
      sf: "trace",
      s: 2,
      ops: [
        [
          "set",
          "shell",
          {
            presentation: {
              running: true,
              rows: [
                {
                  ...first,
                  active: false,
                  state: "ok",
                  meta: "2.00s",
                  segments: [
                    ...first.segments.slice(0, 2),
                    { text: "sleep 2", state: "ok" },
                  ],
                },
                ...waiting.map((row) => ({ ...row, state: "skipped" })),
                { ...last, active: true, state: "running" },
              ],
              output: "partial output",
            },
          },
        ],
      ],
    },
  });
  expect(document.querySelector("mark")).toBeNull();
  const current = document.querySelector('[aria-current="step"]');
  expect(current?.textContent).toContain("printf done");
  const pane = current?.closest("[data-scroll-area-viewport]");
  if (!current || !pane) throw new Error("Missing active shell row");
  expect(pane.scrollTop).toBeGreaterThan(0);
  expect(current.getBoundingClientRect().bottom).toBeLessThanOrEqual(
    pane.getBoundingClientRect().bottom,
  );
  expect(document.body.textContent).toContain("2.00s");
  await expect.element(page.getByText("partial output")).toBeVisible();
});

test("shell without trace stays literal, preserves approval source and does not echo sibling output", async () => {
  const { update } = mount();
  const command = "printf '<img src=x>'";
  await update(
    ...open("plain", [
      {
        id: "shell",
        k: "shell",
        p: { command, presentation: { rows: [], output: "captured" } },
      },
      {
        id: "out",
        k: "ansi",
        p: { role: "omp.tool.bash.output", follow: true, text: "captured" },
      },
      {
        id: "approval",
        k: "col",
        p: { role: "omp.approval.cmd" },
        c: [
          {
            id: "input",
            k: "shell",
            p: {
              presentation: {
                rows: [
                  { detail: "echo original", segments: [{ text: "pseudo()" }] },
                ],
              },
            },
          },
        ],
      },
      { id: "time", k: "elapsed", p: { format: "short", stopped: 1320 } },
    ]),
  );
  await expect.element(page.getByText(command)).toBeVisible();
  await expect.element(page.getByText("echo original")).toBeVisible();
  await expect.element(page.getByText("1.3s")).toBeVisible();
  expect(document.body.textContent).not.toContain("pseudo()");
  expect(document.body.textContent?.match(/captured/g)).toHaveLength(1);
  expect(
    document.querySelector('img[src=x], [aria-current="step"]'),
  ).toBeNull();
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

test("an omp reply previews SVG before the closing tag arrives", async () => {
  const { update } = mount();
  await update(
    ...open("chat", [
      {
        id: "assistant",
        k: "col",
        p: { role: "omp.assistant" },
        c: [{ id: "reply", k: "md", p: { text: "```svg\n<svg><g>" } }],
      },
    ]),
  );
  await update({
    verb: "f",
    body: {
      sf: "chat",
      s: 2,
      ops: [["text", "reply", "append", '<circle r="8"/><path d="M5']],
    },
  });
  await expect.element(page.getByRole("img", { name: "SVG" })).toBeVisible();
  await update({
    verb: "f",
    body: {
      sf: "chat",
      s: 3,
      ops: [["set", "assistant", { interrupted: true }]],
    },
  });
  await expect
    .element(page.getByText('<circle r="8"/>', { exact: false }))
    .toBeVisible();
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
