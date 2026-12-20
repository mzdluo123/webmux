import {
  browserExpectedContext,
  browserStateScope,
  deploymentBase,
} from "./web-base";

// A browser-only notice cannot authenticate anything. It simply makes a tab
// discard its shown UI and return through the existing server login gate.
function authChannel(): BroadcastChannel | undefined {
  if (typeof BroadcastChannel !== "function") return undefined;
  try {
    return new BroadcastChannel("webmux:auth:" + deploymentBase());
  } catch {
    return undefined;
  }
}

function conceal() {
  document.body.hidden = true;
}

export function watchBrowserActor(): (() => void) | undefined {
  const expected = browserExpectedContext();
  if (!expected) return undefined;
  let changing = false;
  const refresh = () => {
    if (changing) return;
    changing = true;
    conceal();
    window.location.replace(location.href);
  };
  const channel = authChannel();
  const notice = (event: MessageEvent) => {
    const hint: unknown = event.data;
    if (
      hint === "signed-out" ||
      (typeof hint === "string" &&
        /^session:[A-Za-z0-9_-]{43}$/.test(hint) &&
        hint !== "session:" + expected)
    )
      refresh();
  };
  const hide = (event: PageTransitionEvent) => {
    if (event.persisted) conceal();
  };
  const restore = (event: PageTransitionEvent) => {
    if (event.persisted) refresh();
  };
  channel?.addEventListener("message", notice);
  channel?.postMessage("session:" + expected);
  window.addEventListener("pagehide", hide);
  window.addEventListener("pageshow", restore);
  return () => {
    channel?.close();
    window.removeEventListener("pagehide", hide);
    window.removeEventListener("pageshow", restore);
  };
}

export function logoutBrowserActor(): void {
  if (typeof browserStateScope() !== "string") return;
  const channel = authChannel();
  channel?.postMessage("signed-out");
  channel?.close();
  conceal();
  window.location.replace(location.href);
}
