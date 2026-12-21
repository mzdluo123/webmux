import "../../src/styles.css";
import { expect, test } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { render } from "vitest-browser-svelte/pure";
import TernSurface from "../../src/components/terminal/TernSurface.svelte";
import type { TernFrame } from "../../src/contracts/tern-schemas";
import {
  type FixtureSocket,
  host,
  inputText,
  installTerminalFixture,
  openTerminalApi,
  reconnected,
} from "./terminal-fixture";

installTerminalFixture();

const generation = "0123456789abcdef";
const sf = "s:1";
const nextRun = "fedcba9876543210";
function position(
  socket: FixtureSocket,
  mode: "reset" | "append",
  run = generation,
) {
  socket.receive(
    4,
    JSON.stringify({
      generation: run,
      mode,
      start: 0,
      end: 0,
      truncated: false,
    }),
  );
  if (mode === "reset") socket.receive(1, "");
}

function snapshot(
  revision: number,
  s: number,
  text: string,
  acked = false,
): TernFrame {
  const main = {
    id: "main",
    k: "col",
    c: [
      { id: "reply", k: "text", p: { text } },
      {
        id: "confirm",
        k: "button",
        p: { text: "Run sample", actions: { click: "run" } },
      },
    ],
  };
  return {
    generation,
    revision,
    kind: "snapshot",
    messages: [
      { verb: "o", body: { id: sf, mode: "inline", listen: true } },
      {
        verb: "f",
        body: {
          sf,
          s,
          ops: [["add", "main", sf, null, main]],
          ...(acked ? { acked: true as const } : {}),
        },
      },
    ],
  };
}
function delta(
  socket: FixtureSocket,
  revision: number,
  s: number,
  text: string,
) {
  socket.receive(
    8,
    JSON.stringify({
      generation,
      revision,
      kind: "delta",
      messages: [
        {
          verb: "f",
          body: { sf, s, ops: [["text", "reply", "append", text]] },
        },
      ],
    }),
  );
}
function events(socket: FixtureSocket, name: string) {
  return socket.sent
    .filter((frame) => frame[0] === 8)
    .map((frame) => JSON.parse(new TextDecoder().decode(frame.subarray(1))))
    .filter(({ event }) => event.ev === name);
}
function observe(socket: FixtureSocket) {
  socket.receive(
    6,
    JSON.stringify({
      controller: null,
      cols: 80,
      rows: 24,
      colorSchemeReports: false,
    }),
  );
}
async function openSurface(visible = true) {
  const { socket, api } = await openTerminalApi();
  position(socket, "reset");
  socket.receive(8, JSON.stringify(snapshot(2, 1, "First", true)));
  await render(TernSurface, {
    transport: api.tern,
    visible,
    focusTerminal: api.focus,
  });
  await expect.element(page.getByText("First", { exact: true })).toBeVisible();
  await expect.poll(() => api.ready).toBe(true);
  return { socket, api };
}

test("Tern paints a replay before granting cumulative credit and uses only xterm for IME", async () => {
  const { socket, api } = await openSurface();
  expect(new URL(socket.url).searchParams.get("tsp")).toBe("1");
  delta(socket, 3, 2, "中文");
  delta(socket, 4, 3, " response");
  await expect.element(page.getByText("First中文 response")).toBeVisible();
  await expect
    .poll(() => events(socket, "ack"))
    .toEqual([{ generation, revision: 4, event: { ev: "ack", sf, s: 3 } }]);
  expect(events(socket, "action")).toEqual([]);
  await page.getByRole("button", { name: "Run sample" }).click();
  expect(events(socket, "action")).toEqual([
    {
      generation,
      revision: 4,
      event: { ev: "action", sf, id: "confirm", act: "run" },
    },
  ]);
  api.focus();
  const input = host().querySelector<HTMLTextAreaElement>(
    ".xterm-helper-textarea",
  )!;
  expect(document.activeElement).toBe(input);
  input.dispatchEvent(
    new CompositionEvent("compositionstart", { bubbles: true }),
  );
  input.value += "中文";
  input.dispatchEvent(
    new InputEvent("input", {
      inputType: "insertCompositionText",
      data: "中文",
      isComposing: true,
      bubbles: true,
      composed: true,
    }),
  );
  input.dispatchEvent(
    new CompositionEvent("compositionend", { data: "中文", bubbles: true }),
  );
  await expect.poll(() => inputText(socket)).toBe("中文");
});

test("mount after a missed snapshot recovers without replaying unrelated history or old actions", async () => {
  const { socket, api } = await openTerminalApi();
  position(socket, "reset");
  socket.receive(8, JSON.stringify(snapshot(2, 1, "Initial")));
  delta(socket, 3, 2, " missed");
  let frame: TernFrame | undefined;
  const unsubscribe = api.tern.subscribe((next) => (frame = next));
  expect(frame).toBeUndefined();
  expect(socket.sent.filter((item) => item[0] === 2)).toHaveLength(1);
  position(socket, "reset");
  socket.receive(8, JSON.stringify(snapshot(3, 2, "Recovered")));
  const before = frame!;
  expect(before.revision).toBe(3);
  socket.drop();
  const second = await reconnected(2);
  second.open();
  second.grantControl();
  position(second, "append");
  second.receive(8, JSON.stringify(snapshot(3, 2, "Recovered")));
  const action = { ev: "action", sf, id: "confirm", act: "run" };
  expect(api.tern.send(before, action)).toBe(false);
  expect(api.tern.send(frame!, action)).toBe(true);
  unsubscribe();
  expect(api.tern.send(frame!, action)).toBe(false);
  expect(events(second, "action")).toEqual([
    { generation, revision: 3, event: action },
  ]);
});

test("a revision gap freezes actions and requests just one authoritative replay", async () => {
  const { socket, api } = await openSurface();
  const button = page
    .getByRole("button", { name: "Run sample" })
    .element() as HTMLButtonElement;
  delta(socket, 4, 3, "unsafe");
  delta(socket, 5, 4, "stale");
  button.click();
  expect(api.tern.writable).toBe(false);
  expect(socket.sent.filter((frame) => frame[0] === 2)).toHaveLength(1);
  expect(events(socket, "action")).toEqual([]);
  await expect.element(page.getByText("First", { exact: true })).toBeVisible();
  position(socket, "reset", nextRun);
  socket.receive(
    8,
    JSON.stringify({ ...snapshot(2, 1, "Replacement"), generation: nextRun }),
  );
  socket.receive(8, JSON.stringify(snapshot(9, 8, "Old generation")));
  button.click();
  await expect.element(page.getByText("Replacement")).toBeVisible();
  expect(events(socket, "action")).toEqual([]);
  await expect
    .poll(() => events(socket, "ack"))
    .toEqual([
      { generation: nextRun, revision: 2, event: { ev: "ack", sf, s: 1 } },
    ]);
});

test("observers and old sockets cannot acknowledge or approve; takeover consults server credit", async () => {
  const { socket, api } = await openSurface();
  observe(socket);
  delta(socket, 3, 2, " observed");
  await expect.element(page.getByText("First observed")).toBeVisible();
  (
    page
      .getByRole("button", { name: "Run sample" })
      .element() as HTMLButtonElement
  ).click();
  expect(api.send("y")).toBe(false);
  expect(inputText(socket)).toBe("");
  expect(events(socket, "action")).toEqual([]);
  expect(events(socket, "ack")).toEqual([]);
  expect(socket.sent.some((frame) => frame[0] === 5)).toBe(false);
  api.claim();
  socket.grantControl();
  expect(socket.sent.filter((frame) => frame[0] === 2)).toHaveLength(1);
  position(socket, "reset");
  socket.receive(8, JSON.stringify(snapshot(3, 2, "Claimed", true)));
  await expect.element(page.getByText("Claimed")).toBeVisible();
  expect(events(socket, "ack")).toEqual([]);
  socket.drop();
  const second = await reconnected(2);
  second.open();
  second.grantControl();
  position(second, "append");
  second.receive(8, JSON.stringify(snapshot(4, 3, "Reconnected")));
  delta(socket, 5, 4, "old");
  await expect
    .element(page.getByText("Reconnected", { exact: true }))
    .toBeVisible();
  await expect
    .poll(() => events(second, "ack"))
    .toEqual([{ generation, revision: 4, event: { ev: "ack", sf, s: 3 } }]);
});

test("a hidden mounted Tern pane still grants credit after applying updates", async () => {
  const { socket } = await openSurface(false);
  delta(socket, 3, 2, " hidden");
  await expect
    .poll(() => events(socket, "ack"))
    .toEqual([{ generation, revision: 3, event: { ev: "ack", sf, s: 2 } }]);
  socket.receive(
    8,
    JSON.stringify({ generation, revision: 4, kind: "delta", messages: [] }),
  );
  await expect.element(page.getByText("First hidden")).not.toBeInTheDocument();
});
