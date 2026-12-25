import { tick, untrack } from "svelte";
import { formValues } from "../../domains/terminal/tern-form.svelte";
import { allowAutomaticInputFocus } from "../shared/input-focus";
import {
  TernPane,
  type TernDocument,
  type TernNode,
  type Props,
} from "./tern-document.svelte";
import type { TernTransport } from "./tern-transport.svelte";

// Keep the subscription and its credit, sizing and input fences together. The
// renderer only sees the current document and operations scoped to that tree.
export function createTernSurface(options: {
  transport(): TernTransport;
  visible(): boolean;
  root(): HTMLElement | undefined;
  focusTerminal(): void;
  active(): boolean;
  escape(): void;
}) {
  const transport = $derived(options.transport());
  const pane = $derived.by(() => {
    // A different transport is a different session, even before its first snapshot.
    void transport;
    return new TernPane();
  });
  const current = $derived(pane.current);
  let pageVisible = $state(!document.hidden);
  const showing = $derived(options.visible() && pageVisible);

  $effect(() => {
    const target = pane;
    return transport.subscribe((frame) => untrack(() => target.receive(frame)));
  });

  const view = {
    get blobs() {
      return pane.blobs;
    },
    get history() {
      return pane.history;
    },
    get sessionId() {
      return transport.sessionId;
    },
    get current() {
      return current;
    },
    get active() {
      return showing;
    },
    get writable() {
      return (
        showing && transport.writable && !!current?.listen && !current.closed
      );
    },
    get claimable() {
      return (
        showing && transport.claimable && !!current?.listen && !current.closed
      );
    },
    claim() {
      if (!view.claimable) return;
      // Focus within the user's gesture; keys stay blocked until control and
      // its replay arrive.
      options.focusTerminal();
      void transport.claim();
    },
    get focus() {
      return current?.focus;
    },
    focusTerminal() {
      if (view.writable) options.focusTerminal();
    },
    restoreFocus(
      event?: Event,
      trigger?: HTMLElement | null,
      popup?: HTMLElement | null,
    ) {
      if (!view.writable || !options.active()) return;
      // A closing focus scope otherwise restores its own trigger *after*
      // the user clicked the editor. Never override a new destination.
      event?.preventDefault();
      if (!allowAutomaticInputFocus()) return;
      const surface = current;
      void tick().then(() => {
        if (
          !options.active() ||
          !view.writable ||
          current !== surface ||
          !options.root()?.isConnected
        )
          return;
        const owner = document.activeElement;
        // Animated content can still be mounted after its focus trap closes.
        if (
          owner === document.body ||
          owner === trigger ||
          popup?.contains(owner)
        )
          options.focusTerminal();
      });
    },
    escape() {
      if (!view.writable) return;
      options.escape();
      const owner = document.activeElement;
      if (owner instanceof HTMLElement && options.root()?.contains(owner))
        view.restoreFocus(undefined, owner);
    },
    send(node: TernNode, event: Props) {
      const frame = pane.frame;
      if (!frame || !view.writable || current?.nodes.get(node.id) !== node)
        return false;
      for (let n: typeof node | undefined = node; n; n = n.parent) {
        if (n.props.disabled || n.props.hidden || n.props.folded) return false;
      }
      if (event.ev === "error" && event.sheet)
        return transport.send(frame, { sf: current.id, ...event });
      const form =
        event.ev === "change" ||
        event.ev === "action" ||
        event.ev === "select" ||
        event.ev === "activate"
          ? formValues(node)
          : undefined;
      return transport.send(frame, {
        sf: current.id,
        id: node.id,
        ...event,
        ...form,
      });
    },
  };

  // This effect runs after DOM commit. A visible pane returns at most one
  // cumulative credit per paint; background tabs can't rely on animation frames.
  $effect(() => {
    const frame = pane.frame;
    if (!frame || !transport.writable) return;
    const target = pane;
    const ack = () => {
      for (const surface of target.surfaces.values()) {
        const s = surface.pending;
        if (
          s !== undefined &&
          transport.send(frame, { ev: "ack", sf: surface.id, s })
        ) {
          surface.pending = undefined;
        }
      }
    };
    if (!showing) {
      untrack(ack);
      return;
    }
    const animation = requestAnimationFrame(ack);
    return () => cancelAnimationFrame(animation);
  });

  $effect(() => {
    const changed = () => {
      pageVisible = !document.hidden;
    };
    document.addEventListener("visibilitychange", changed);
    return () => document.removeEventListener("visibilitychange", changed);
  });

  $effect(() => {
    if (!transport.writable || !current?.listen || current.closed) return;
    const html = document.documentElement;
    let dark = html.classList.contains("dark");
    const observer = new MutationObserver(() => {
      const next = html.classList.contains("dark");
      if (
        next !== dark &&
        pane.frame &&
        transport.send(pane.frame, { ev: "theme", dark: next })
      )
        dark = next;
    });
    observer.observe(html, { attributes: true, attributeFilter: ["class"] });
    return () => observer.disconnect();
  });

  let measured: TernDocument | undefined;
  let size = "";
  let shown: boolean | undefined;
  $effect(() => {
    const element = options.root();
    const surface = current;
    if (!element || !surface?.listen || surface.closed || !transport.writable) {
      measured = undefined;
      return;
    }
    const sf = surface.id;
    if (measured !== surface) {
      measured = surface;
      size = "";
      shown = undefined;
    }
    const live = showing;
    if (!live) {
      untrack(() => {
        if (
          shown !== false &&
          pane.frame &&
          transport.send(pane.frame, { ev: "visible", sf, visible: false })
        )
          shown = false;
      });
      return;
    }
    const { cols: fullCols, rows } = transport;
    const content =
      element.querySelector<HTMLElement>("[data-tern-content]") ?? element;
    const measure = () => {
      const frame = pane.frame;
      if (!frame) return;
      const { clientWidth, clientHeight } = element;
      if (fullCols && rows && clientWidth && clientHeight) {
        const cell = { w: clientWidth / fullCols, h: clientHeight / rows };
        const cols = Math.max(1, Math.round(content.clientWidth / cell.w));
        const key = `${cols}:${cell.w}:${cell.h}`;
        if (
          size !== key &&
          transport.send(frame, { ev: "resize", sf, cols, cell, visible: live })
        ) {
          size = key;
          shown = live;
        }
      }
      if (
        shown !== live &&
        transport.send(frame, { ev: "visible", sf, visible: live })
      )
        shown = live;
    };
    // The first observation runs after layout, including on cache activation.
    const observer = new ResizeObserver(measure);
    observer.observe(element);
    if (content !== element) observer.observe(content);
    return () => observer.disconnect();
  });

  return view;
}
