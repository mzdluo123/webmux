import { expect, test } from "vite-plus/test";
import {
  createTernTransport,
  type TernFrame,
} from "../../src/hooks/terminal/tern-transport.svelte";

test("UTF-8 event limits exclude the envelope and only changes can exceed an APC", () => {
  const sent: Uint8Array[] = [];
  const channel = createTernTransport({
    controlling: () => true,
    claimable: () => false,
    claim: () => {},
    accepting: () => true,
    replay: () => {
      throw new Error("unexpected replay");
    },
    send(bytes) {
      sent.push(bytes);
      return true;
    },
  });
  const frame: TernFrame = {
    generation: "0000000000000001",
    revision: 2,
    kind: "snapshot",
    messages: [],
  };
  channel.position(frame.generation);
  const unsubscribe = channel.transport.subscribe((received) =>
    expect(received).toBe(frame),
  );
  channel.receive(frame);
  for (const [ev, limit] of [
    ["action", 65536],
    ["change", 900 << 10],
  ] as const) {
    const event = { ev, id: "editor", sf: "inline", value: "" };
    const remaining = limit - JSON.stringify(event).length;
    event.value =
      "界".repeat(Math.floor(remaining / 3)) + "x".repeat(remaining % 3);
    expect(channel.transport.send(frame, event)).toBe(true);
    expect(
      channel.transport.send(frame, { ...event, value: event.value + "x" }),
    ).toBe(false);
    expect(JSON.parse(new TextDecoder().decode(sent.at(-1))).event).toEqual(
      event,
    );
  }
  expect(sent).toHaveLength(2);
  unsubscribe();
});
