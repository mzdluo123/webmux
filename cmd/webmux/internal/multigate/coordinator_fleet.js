// Generated from web/fleet-preview by generate-coordinator-shell.mjs.


















const nodeId = /^[A-Za-z0-9][A-Za-z0-9_.-]{0,95}$/;
const safeLabel = /[\p{Cc}\p{Cf}]/u;
const fieldSet = new Set(["id", "label", "status"]);
const allowedStates = new Set         (["online", "offline", "unknown"]);

/** The server must project before serialization; this guard also rejects drift. */
function decodeFleet(value         )                              {
  if (!Array.isArray(value) || value.length > 1024) return null;
  const ids = new Set        ();
  const next              = [];
  for (const raw of value) {
    if (raw === null || typeof raw !== "object" || Array.isArray(raw)) return null;
    const fields = Object.keys(raw);
    if (fields.length !== 3 || fields.some(field => !fieldSet.has(field))) return null;
    const {id, label, status} = raw                           ;
    if (typeof id !== "string" || !nodeId.test(id) || ids.has(id) ||
        typeof label !== "string" || !label.trim() || label.length > 128 ||
        safeLabel.test(label) || !allowedStates.has(status)) return null;
    ids.add(id);
    next.push(Object.freeze({id, label, status: status          }));
  }
  return Object.freeze(next);
}

function bindFleet(port           , render                             ) {
  const lifecycle = new AbortController();
  let nodes                       = [];
  let phase                      = "loading";
  let selection                                                   = null;
  let failed = false;
  let unsubscribe             = () => {};
  const sharePresence = () => {
    if (!lifecycle.signal.aborted && document.querySelector("#fleet-terminal")) {
      document.dispatchEvent(new CustomEvent("webmux-coordinator-presence",{detail:nodes}));
    }
  };
  if (document.querySelector("#fleet-terminal")) {
    document.addEventListener("webmux-coordinator-presence-request",sharePresence,{signal:lifecycle.signal});
  }
  const paint = () => {
    if (!lifecycle.signal.aborted) {
      render({nodes, phase, selecting: selection?.id ?? null, failed});
      sharePresence();
    }
  };
  const stopSelection = () => {
    const active = selection;
    selection = null;
    active?.controller.abort();
  };
  const unavailable = () => {
    if (lifecycle.signal.aborted) return;
    nodes = [];
    phase = "unavailable";
    failed = false;
    stopSelection();
    paint();
  };
  paint();
  try {
    unsubscribe = port.subscribe({
      signal: lifecycle.signal,
      unavailable,
      snapshot(payload) {
        if (lifecycle.signal.aborted) return;
        const next = decodeFleet(payload);
        if (next === null) { unavailable(); return; }
        nodes = next;
        phase = "ready";
        if (selection && !next.some(node => node.id === selection?.id && node.status === "online")) {
          stopSelection();
        }
        paint();
      },
    });
  } catch {
    unavailable();
  }
  return {
    async select(id        )                   {
      if (lifecycle.signal.aborted || phase !== "ready" ||
          !nodes.some(node => node.id === id && node.status === "online") ||
          selection?.id === id) return false;
      stopSelection();
      // Abort listeners are synchronous. They may already have reported a
      // transport loss or mounted another selection before this call resumes.
      if (lifecycle.signal.aborted || phase !== "ready" || selection ||
          !nodes.some(node => node.id === id && node.status === "online")) return false;
      const attempt = {id, controller: new AbortController()};
      selection = attempt;
      failed = false;
      paint();
      try {
        // Rendering is injected; recheck in case it closes the view synchronously.
        if (attempt.controller.signal.aborted || lifecycle.signal.aborted) return false;
        await port.select(id, attempt.controller.signal);
        return selection === attempt && !lifecycle.signal.aborted;
      } catch {
        if (selection === attempt && !lifecycle.signal.aborted) failed = true;
        return false;
      } finally {
        if (selection === attempt) { selection = null; paint(); }
      }
    },
    close() {
      if (lifecycle.signal.aborted) return;
      lifecycle.abort();
      stopSelection();
      unsubscribe();
    },
  };
}

/** Apply only to reviewed application-local route constants after integration. */
function fleetPublicPath(basePath        , route        )         {
  const segment = /^[A-Za-z0-9_~-][A-Za-z0-9_.~-]*$/;
  const valid = (value        ) => value.startsWith("/") &&
    value.slice(1).split("/").every(part => segment.test(part));
  if ((basePath !== "" && !valid(basePath)) || (!valid(route) && route !== "/")) {
    throw new Error("invalid application path");
  }
  return basePath + route;
}


/** Unmounted by default. This consumes no URL, token, storage, or global state. */
function mountFleetView(container             , port           , text           , selectable = true) {
  const doc = container.ownerDocument;
  const heading = doc.createElement("h2");
  heading.textContent = text.heading;
  const live = doc.createElement("p");
  live.setAttribute("role", "status");
  const list = doc.createElement("ul");
  container.replaceChildren(heading, live, list);
  const buttons = new Map                                                                                                      ();
  const events = new AbortController();
  const ids = new WeakMap                     ();
  const binding = bindFleet(port, state => {
    live.textContent = state.failed ? text.failed : state.selecting !== null ? text.pending :
      state.phase === "loading" ? text.loading : state.phase === "unavailable" ? text.unavailable :
      state.nodes.length === 0 ? text.empty : "";
    const keep = new Set(state.nodes.map(node => node.id));
    for (const [id, row] of buttons) {
      if (!keep.has(id)) { row.item.remove(); buttons.delete(id); }
    }
    let cursor = list.firstElementChild;
    for (const node of state.nodes) {
      let row = buttons.get(node.id);
      if (!row) {
        const item = doc.createElement("li");
        const control = selectable ? doc.createElement("button") : doc.createElement("span");
        if (control.tagName === "BUTTON") {
          (control                     ).type = "button";
          ids.set(control, node.id);
        }
        const status = doc.createElement("span");
        item.append(control, status);
        row = {item, control, status};
        buttons.set(node.id, row);
      }
      row.control.textContent = node.label;
      if (row.control.tagName === "BUTTON") {
        (row.control                     ).disabled = node.status !== "online" || state.selecting === node.id;
      }
      row.status.textContent = text.statuses[node.status];
      if (cursor !== row.item) list.insertBefore(row.item, cursor);
      cursor = row.item.nextElementSibling;
    }
  });
  list.addEventListener("click", event => {
    const id = event.target ? ids.get(event.target) : undefined;
    if (id !== undefined) void binding.select(id);
  }, {signal: events.signal});
  return () => {
    events.abort();
    try { binding.close(); } finally {
      buttons.clear();
      container.replaceChildren();
    }
  };
}



const MAX_SNAPSHOT = 1024 * 1024;

/** UTF-8 SSE, default/explicit snapshot events; bounded even with no delimiter. */
async function readFleetSnapshots(stream                            , receive                            ) {
  const reader = stream.getReader();
  const decoder = new TextDecoder("utf-8", { fatal: true });
  let buffer = "", frame = "", type = "";
  function consume(line        ) {
    if (line.endsWith("\r")) line = line.slice(0, -1);
    if (!line) {
      if (frame && (!type || type === "message" || type === "snapshot")) receive(JSON.parse(frame));
      frame = ""; type = ""; return;
    }
    if (line.startsWith(":")) return;
    const colon = line.indexOf(":");
    const key = colon < 0 ? line : line.slice(0, colon);
    const value = colon < 0 ? "" : line.slice(colon + 1).replace(/^ /, "");
    if (key === "event") type = value;
    if (key === "data") {
      frame += value + "\n";
      if (frame.length > MAX_SNAPSHOT) throw new Error("Fleet event too large");
    }
  }
  try {
    while (true) {
      const { done, value } = await reader.read();
      if (done) return;
      buffer += decoder.decode(value, { stream: true });
      let end        ;
      while ((end = buffer.indexOf("\n")) !== -1) {
        if (end > MAX_SNAPSHOT) throw new Error("Fleet event line too large");
        consume(buffer.slice(0, end));
        buffer = buffer.slice(end + 1);
      }
      if (buffer.length > MAX_SNAPSHOT) throw new Error("Fleet event line too large");
    }
  } finally {
    try { await reader.cancel(); } catch { /* fetch aborted or returned error */ }
    reader.releaseLock();
  }
}

/** Only a reviewed coordinator entry supplies this mode. No stock global import. */
function mountCoordinatorFleet(root             , options





 ) {
  if (options.mode !== "coordinator") throw new Error("Fleet requires coordinator mode");
  const presence = fleetPublicPath(options.basePath, options.presenceRoute);
  return mountFleetView(root, {
    subscribe(events) {
      const stream = new AbortController();
      const abort = () => stream.abort();
      events.signal.addEventListener("abort", abort, { once: true });
      void (async () => {
        try {
          // A same-origin GET may omit Origin. POST causes normal browsers to
          // emit Origin without a spoofable client-authentication header.
          const response = await fetch(presence, {
            method: "POST", headers: { Accept: "text/event-stream" }, credentials: "same-origin",
            redirect: "error", cache: "no-store", signal: stream.signal,
          });
          if (!response.ok || !response.body || !/^text\/event-stream(?:;|$)/i.test(response.headers.get("content-type") ?? "")) {
            throw new Error("Invalid presence response");
          }
          await readFleetSnapshots(response.body, events.snapshot);
        } catch { /* only generic unavailable status goes to the UI */ }
        finally {
          if (!stream.signal.aborted) events.unavailable();
        }
      })();
      return () => {
        events.signal.removeEventListener("abort", abort);
        stream.abort();
      };
    },
    select: options.selectNode ?? (async () => { throw new Error("Fleet selection unavailable"); }),
  }, options.text, options.selectNode !== undefined);
}



/** Review alongside multigate.FleetPresenceRoute. Only the authenticated
 *  coordinator shell imports this entry; no loading in the native/stock app. */
const coordinatorPresencePath = "/__webmux/coordinator/presence";












/** With no actual owned-terminal transport the panel is status-only. */
function registerCoordinatorFleet(container             , shell                  ) {
  return mountCoordinatorFleet(container, {
    mode: "coordinator", basePath: shell.deploymentBase, presenceRoute: coordinatorPresencePath,
    ...(shell.attachOwnedTerminal ? { selectNode: shell.attachOwnedTerminal } : {}), text: shell.text,
  });
}
const anchor = document.querySelector("#fleet");
if (anchor) {
  const close = registerCoordinatorFleet(anchor, {
    deploymentBase: anchor.dataset.base ?? "",
    text: {heading:"可用节点",loading:"正在连接…",unavailable:"当前无法读取节点。",empty:"暂无授权节点。",
      pending:"正在连接节点…",failed:"连接未完成，请重试。",statuses:{online:"在线",offline:"离线",unknown:"未知"}}
  });
  window.addEventListener("pagehide", close, {once:true});
}
