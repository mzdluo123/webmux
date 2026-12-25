import "../../src/styles.css";
import { afterEach, vi } from "vite-plus/test";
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

export function mount(writable = true) {
  let listener: ((frame: TernFrame) => void) | undefined;
  let revision = 0;
  const sent: Record<string, unknown>[] = [];
  const focusTerminal = vi.fn();
  const escape = vi.fn();
  const transport: TernTransport = {
    cols: 80,
    rows: 24,
    writable,
    claimable: false,
    claim: () => Promise.resolve(writable),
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
  const props = { transport, focusTerminal, escape, visible: true };
  const rendered = render(TernSurface, props);
  async function setVisible(visible: boolean) {
    await (await rendered).rerender({ ...props, visible });
  }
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
  return { update, sent, focusTerminal, escape, setVisible };
}

export function open(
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
