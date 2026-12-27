import { expect, test } from "vite-plus/test";
import {
  allowsTerminalInput,
  initialTerminalConnection,
  sessionProfile,
  sessionRuntime,
  shouldReattachTerminal,
} from "../src/domains/sessions/session-runtime";

const chat = {
  state: "active",
  view: "chat",
  agent: { name: "omp", title: "omp", icon: "pi", sessionId: "native-session" },
  transition: null,
} as const;
const enhanced = { ...chat, ternChat: true };

test("only a normal chat launch may pass ACP configuration and permission overrides", () => {
  expect(sessionProfile({}, "chat").transport).toBe("acp");
  expect(sessionProfile({}, "terminal").transport).toBe("pty");
  expect(sessionProfile(enhanced, "chat").transport).toBe("pty");
  expect(sessionProfile(enhanced, "terminal").transport).toBe("pty");
});

test("Tern chat attaches a PTY but only the controlling surface can write", () => {
  const runtime = sessionRuntime(enhanced);
  expect(initialTerminalConnection(enhanced)).toBe("connecting");
  expect(shouldReattachTerminal(enhanced, "moved")).toBe(true);
  expect(shouldReattachTerminal(enhanced, "connected")).toBe(false);
  expect(runtime.mode).toBe("tern-chat");
  expect(runtime.showAcp).toBe(false);
  expect(runtime.capabilities).toMatchObject({
    nativeSurface: true,
    webmuxInput: false,
    quickCommands: true,
    promptQueue: false,
    handoffSource: true,
    handoffTarget: false,
  });
  expect(allowsTerminalInput(runtime, false)).toBe(false);
  expect(allowsTerminalInput(runtime, true)).toBe(true);
});

test("switching back to ANSI restores draft input without enabling ACP on a Tern configuration", () => {
  const ansi = { ...enhanced, view: "terminal" } as const;
  const runtime = sessionRuntime(ansi);
  expect(shouldReattachTerminal(ansi, "moved")).toBe(true);
  expect(sessionProfile(ansi, "chat").transport).toBe("pty");
  expect(allowsTerminalInput(runtime, false)).toBe(true);
  expect(runtime.capabilities).toMatchObject({
    terminalTools: true,
    webmuxInput: true,
    nativeSurface: false,
    promptQueue: false,
  });
});

test("every view of an identified conversation can hand off its history", () => {
  for (const source of [chat, enhanced])
    for (const view of ["chat", "terminal"] as const) {
      const session = { ...source, view };
      expect(sessionRuntime(session).capabilities.handoffSource).toBe(true);
      const agent = { ...session.agent, sessionId: null };
      for (const unidentified of [
        { ...session, agent },
        { ...session, agent: null },
      ])
        expect(sessionRuntime(unidentified).capabilities.handoffSource).toBe(
          false,
        );
    }
});

test("ordinary ACP retains its queue while only an identified idle agent accepts handoff", () => {
  const runtime = sessionRuntime(chat);
  expect(initialTerminalConnection(chat)).toBe("moved");
  expect(shouldReattachTerminal(chat, "moved")).toBe(false);
  expect(runtime.showAcp).toBe(true);
  expect(allowsTerminalInput(runtime, true)).toBe(false);
  expect(runtime.capabilities).toMatchObject({
    promptQueue: true,
    handoffTarget: true,
  });
  for (const agent of [
    { ...chat.agent, work: "editing" },
    { ...chat.agent, sessionId: null },
  ]) {
    const { capabilities } = sessionRuntime({ ...chat, agent });
    expect(capabilities.promptQueue).toBe(true);
    expect(capabilities.handoffTarget).toBe(false);
  }
});

test("both local progress and remote transitions fence input before the next run draws", () => {
  for (const source of [chat, enhanced]) {
    const moving = {
      ...source,
      transition: { to: "terminal", phase: "stopping" },
    } as const;
    expect(shouldReattachTerminal(moving, "moved")).toBe(false);
    for (const runtime of [
      sessionRuntime(moving),
      sessionRuntime(source, "switching"),
    ]) {
      expect(allowsTerminalInput(runtime, true)).toBe(false);
      expect(runtime.capabilities).toMatchObject({
        webmuxInput: false,
        quickCommands: false,
        promptQueue: false,
        handoffTarget: false,
        handoffSource: false,
      });
    }
  }
});

test("recovery does not reattach either archived transport or turn a Tern record into an ACP conversation", () => {
  for (const source of [chat, enhanced]) {
    const record = { ...source, state: "interrupted" } as const;
    expect(initialTerminalConnection(record)).toBe("missing");
    expect(shouldReattachTerminal(record, "moved")).toBe(false);
    const runtime = sessionRuntime(record, "recovery");
    expect(runtime.showAcp).toBe(false);
    expect(allowsTerminalInput(runtime, true)).toBe(false);
    expect(runtime.capabilities).toMatchObject({
      promptQueue: false,
      nativeSurface: false,
      handoffSource: true,
      handoffTarget: false,
    });
  }
  const history = sessionRuntime({ ...chat, state: "closed" }, "chat");
  expect(history.showAcp).toBe(true);
  expect(history.capabilities.handoffSource).toBe(true);
  expect(history.capabilities.promptQueue).toBe(false);
});
