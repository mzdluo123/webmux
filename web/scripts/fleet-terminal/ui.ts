import { Terminal } from "@xterm/xterm";
import { FitAddon } from "@xterm/addon-fit";
import {
  attachExistingTerminal,
  type Cursor,
  type ExistingTerminal,
} from "./transport.js";
import { fleetPublicPath } from "./path.js";

type Assignment = ExistingTerminal & {
  canSelect: boolean;
  workspace?: boolean;
};
type FleetPresence = Readonly<{
  id: string;
  status: "online" | "offline" | "unknown";
}>;
const nodePattern = /^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$/;
const terminalPattern = /^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$/;
const enc = new TextEncoder();
const listRoute = "/__webmux/coordinator/assignments";
const selectRoute = "/__webmux/coordinator/select-existing";

function assignments(value: unknown): Assignment[] {
  if (!Array.isArray(value) || value.length > 4096)
    throw new Error("invalid catalogue");
  return value.map((raw: unknown) => {
    if (raw === null || typeof raw !== "object" || Array.isArray(raw))
      throw new Error("invalid assignment");
    const row = raw as Record<string, unknown>;
    if (
      row.workspace === true &&
      Object.keys(row).length === 4 &&
      typeof row.node === "string" &&
      nodePattern.test(row.node) &&
      row.terminal === "" &&
      row.canSelect === false
    ) {
      return {
        node: row.node,
        terminal: "",
        canSelect: false,
        workspace: true,
      };
    }
    if (
      Object.keys(row).length !== 3 ||
      typeof row.node !== "string" ||
      !nodePattern.test(row.node) ||
      typeof row.terminal !== "string" ||
      !terminalPattern.test(row.terminal) ||
      typeof row.canSelect !== "boolean"
    ) {
      throw new Error("invalid catalogue assignment");
    }
    return { node: row.node, terminal: row.terminal, canSelect: row.canSelect };
  });
}

function coordinatorTerminal(root: HTMLElement): void {
  const doc = root.ownerDocument;
  const base = root.dataset.base ?? "";
  const list = root.querySelector<HTMLUListElement>("[data-assignments]");
  const status = root.querySelector<HTMLElement>("[data-terminal-status]");
  const output = root.querySelector<HTMLElement>("[data-terminal-output]");
  const reconnect = root.querySelector<HTMLButtonElement>(
    "[data-terminal-reconnect]",
  );
  const disconnect = root.querySelector<HTMLButtonElement>(
    "[data-terminal-disconnect]",
  );
  if (!list || !status || !output || !reconnect || !disconnect) return;
  const page = new AbortController();
  const nonce = root.dataset.styleNonce ?? "";
  if (!/^[A-Za-z0-9_-]{26,64}$/.test(nonce)) return;
  // xterm's documented override is per instance. Only its style elements
  // inherit the CSP style nonce; never modify the global document prototype.
  const scopedDocument = new Proxy(doc, {
    get(target, key) {
      if (key === "createElement") {
        return (name: string, options?: ElementCreationOptions) => {
          const element = target.createElement(name, options);
          if (name === "style") element.nonce = nonce;
          return element;
        };
      }
      const value: unknown = Reflect.get(target, key, target);
      return typeof value === "function" ? value.bind(target) : value;
    },
  });
  let pane: ReturnType<typeof createPane> | undefined;
  let displayed: Assignment | undefined, resume: Cursor | undefined;
  let conn: ReturnType<typeof attachExistingTerminal> | undefined;
  let lastSize = "";
  let serial = 0,
    fitFrame = 0,
    request: AbortController | undefined;
  let nodeStatus = new Map<string, FleetPresence["status"]>();
  const rows: {
    pick: HTMLButtonElement;
    state: HTMLElement;
    row: Assignment;
  }[] = [];
  const sendSize = () => {
    if (fitFrame) cancelAnimationFrame(fitFrame);
    fitFrame = requestAnimationFrame(() => {
      fitFrame = 0;
      const current = pane;
      if (!current || output.hidden || page.signal.aborted) return;
      current.fit.fit();
      const size = current.terminal.cols + "x" + current.terminal.rows;
      if (
        size !== lastSize &&
        conn?.resize(current.terminal.cols, current.terminal.rows)
      )
        lastSize = size;
    });
  };
  const watch = new ResizeObserver(sendSize);
  watch.observe(output);
  function createPane() {
    const terminal = new Terminal({
      documentOverride: scopedDocument,
      allowProposedApi: false,
      convertEol: false,
      scrollback: 5000,
    });
    const fit = new FitAddon();
    terminal.loadAddon(fit);
    terminal.open(output!);
    const input = terminal.onData((data: string) => {
      if (pane?.terminal === terminal && !conn?.sendInput(enc.encode(data)))
        status!.textContent = "当前无法发送输入。";
    });
    return { terminal, fit, input };
  }
  function discardPane() {
    const old = pane;
    pane = undefined;
    old?.input.dispose();
    old?.terminal.dispose();
    output!.replaceChildren();
  }
  const refresh = () => {
    for (const { pick, row, state } of rows) {
      const known = nodeStatus.get(row.node);
      state.textContent =
        known === "online"
          ? "在线，连接时核验会话"
          : known === "offline"
            ? "离线"
            : "未知";
      pick.disabled = known !== "online";
    }
    reconnect.disabled =
      !displayed ||
      !resume ||
      !!conn ||
      nodeStatus.get(displayed.node) !== "online";
    disconnect.disabled = !conn && !request;
  };
  const presence = (event: Event) => {
    const v: unknown = (event as CustomEvent<unknown>).detail;
    nodeStatus = new Map();
    if (Array.isArray(v)) {
      for (const n of v as FleetPresence[]) {
        if (
          typeof n?.id === "string" &&
          nodePattern.test(n.id) &&
          (n.status === "online" ||
            n.status === "offline" ||
            n.status === "unknown")
        ) {
          nodeStatus.set(n.id, n.status);
        }
      }
    }
    refresh();
  };
  doc.addEventListener("webmux-coordinator-presence", presence, {
    signal: page.signal,
  });
  doc.dispatchEvent(new Event("webmux-coordinator-presence-request"));
  const stop = () => {
    serial++;
    request?.abort();
    request = undefined;
    const old = conn;
    conn = undefined;
    old?.close();
    refresh();
    return old;
  };
  async function connect(row: Assignment, reconnecting: boolean) {
    if (nodeStatus.get(row.node) !== "online" || page.signal.aborted) return;
    const prev = stop(),
      id = serial;
    const oldResume =
      reconnecting &&
      displayed?.node === row.node &&
      displayed?.terminal === row.terminal
        ? resume
        : undefined;
    if (reconnecting && !oldResume) return;
    await prev?.closed;
    if (id !== serial || page.signal.aborted) return;
    const pending = new AbortController();
    request = pending;
    displayed = row;
    resume = oldResume;
    status.textContent = reconnecting
      ? "正在重新核验已有会话…"
      : "正在核验已有会话…";
    refresh();
    try {
      // A fresh explicit selection may publish only the authorized existing run.
      // Reconnection never republishes and never resends buffered input.
      if (!reconnecting && row.canSelect) {
        const reply = await fetch(fleetPublicPath(base, selectRoute), {
          method: "POST",
          credentials: "same-origin",
          redirect: "error",
          cache: "no-store",
          signal: pending.signal,
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ node: row.node, terminal: row.terminal }),
        });
        if (reply.status !== 204) throw new Error("selection denied");
      }
      if (id !== serial || pending.signal.aborted || page.signal.aborted)
        return;
      output.hidden = false;
      if (!oldResume) discardPane();
      const current = (pane ??= createPane());
      const terminal = current.terminal;
      const write = (bytes: Uint8Array) =>
        new Promise<void>((done) => {
          terminal.write(bytes, () => {
            done();
            if (pane === current) sendSize();
          });
        });
      const client = attachExistingTerminal(
        base,
        row,
        {
          append: write,
          reset: async (bytes, truncated) => {
            terminal.reset();
            if (truncated) status.textContent = "旧输出超出可重放范围。";
            await write(bytes);
          },
        },
        oldResume,
      );
      conn = client;
      lastSize = "";
      request = undefined;
      terminal.focus();
      void client.ready.then((ok) => {
        if (!ok || id !== serial || page.signal.aborted) return;
        if (!status.textContent?.includes("超出"))
          status.textContent = "已连接现有终端。";
        sendSize();
      });
      refresh();
      void client.closed.then(() => {
        if (id !== serial || page.signal.aborted) return;
        resume = client.checkpoint();
        conn = undefined;
        status.textContent = resume
          ? "连接已结束，可以重新核验此会话。"
          : client.renderUnconfirmed()
            ? "终端输出未完整显示；请重新打开该终端。"
            : "终端无法连接或没有权限。";
        refresh();
      });
    } catch {
      if (id !== serial || page.signal.aborted) return;
      request = undefined;
      status.textContent = "终端无法连接或没有权限。";
      refresh();
    }
  }
  reconnect.addEventListener(
    "click",
    () => {
      if (displayed) void connect(displayed, true);
    },
    { signal: page.signal },
  );
  disconnect.addEventListener(
    "click",
    () => {
      const old = stop();
      const stoppedAt = serial;
      if (old)
        void old.closed.then(() => {
          if (stoppedAt === serial && !conn && !request) {
            resume = old.checkpoint();
            refresh();
          }
        });
      status.textContent = "已断开浏览器连接。";
    },
    { signal: page.signal },
  );
  window.addEventListener(
    "pagehide",
    () => {
      const old = stop();
      page.abort();
      watch.disconnect();
      if (fitFrame) cancelAnimationFrame(fitFrame);
      if (old) void old.closed.then(discardPane);
      else discardPane();
    },
    { once: true, signal: page.signal },
  );
  void (async () => {
    try {
      const res = await fetch(fleetPublicPath(base, listRoute), {
        method: "POST",
        credentials: "same-origin",
        redirect: "error",
        cache: "no-store",
        signal: page.signal,
        headers: { Accept: "application/json" },
      });
      if (!res.ok) throw new Error("catalogue unavailable");
      for (const row of assignments(await res.json())) {
        const li = doc.createElement("li"),
          pick = doc.createElement("button"),
          state = doc.createElement("span");
        pick.type = "button";
        pick.textContent = row.workspace
          ? row.node
          : row.node + " / " + row.terminal;
        pick.addEventListener(
          "click",
          () => {
            if (row.workspace) {
              location.assign(
                fleetPublicPath(base, "/nodes/" + row.node) + "/",
              );
              return;
            }
            void connect(row, false);
          },
          { signal: page.signal },
        );
        li.append(pick, state);
        list.append(li);
        rows.push({ pick, state, row });
      }
      status.textContent = rows.length
        ? "选择工作区或终端。"
        : "当前账号没有可用的工作区或终端。";
      refresh();
    } catch {
      if (!page.signal.aborted)
        status.textContent = "无法读取工作区和终端列表。";
    }
  })();
}
const root = document.querySelector<HTMLElement>("#fleet-terminal");
if (root) coordinatorTerminal(root);
