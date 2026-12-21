import { onMount, untrack } from "svelte";
import type { Terminal } from "@xterm/xterm";
import { SearchAddon } from "@xterm/addon-search";
import {
  executeTerminalFind,
  terminalFindError,
  terminalFindLimit,
  type TerminalController as GridController,
  type TerminalFindOptions,
  type TerminalFindResults,
} from "../../domains/terminal/terminal-search";
import { terminalFont } from "./terminal-font-preference.svelte";
import {
  isPointerHoverReport,
  modifiedInput,
  type Modifiers,
} from "../../domains/terminal/terminal-keys";
import { hasTouchInput } from "../../platform/touch-input";
import { attachTouchGestures } from "./touch";
import {
  createTerminalRenderer,
  mountTerminalWhenReady,
  type TerminalRenderer,
} from "./terminal-renderer";
import {
  attachTerminalInput,
  bindTerminalViewport,
  fitTerminalGrid,
  resizeTerminalGrid,
  toggleTerminalKeyboard,
  type TerminalClipboard,
  type TerminalUserInput,
} from "./terminal-input";
import { createTerminalSocket } from "./terminal-socket.svelte";
import { useTerminalReadiness } from "./terminal-readiness.svelte";
import type { SessionCacheTier } from "../../domains/sessions/session-cache";
import type { TernTransport } from "./tern-transport.svelte";

export interface TerminalController extends GridController {
  readonly tern: TernTransport;
  readonly surfaceOpened: boolean;
}

// A single parsed model and socket survive terminal view and hybrid switches.
export function useTerminal(
  getContainer: () => HTMLDivElement,
  id: string,
  clipboard: TerminalClipboard,
  isVisible: () => boolean = () => true,
  userInput?: TerminalUserInput,
  isKeyboardDismissed: () => boolean = () => false,
  isSizeLocked: () => boolean = () => false,
  isActive: () => boolean = () => true,
  manageChrome = true,
  // A soft keyboard opened from the keyboard button: keep the grid while
  // only the host height changes. Width and font changes still refit.
  isHeightHeld: () => boolean = () => false,
  initialConnection: "connecting" | "missing" | "moved" = "connecting",
): TerminalController {
  let terminal = $state.raw<Terminal>();
  let renderer: TerminalRenderer | undefined;
  let cacheTier: SessionCacheTier = "active";
  let scrollOnFit = false;
  let sized = false;
  let fitWidth = 0;
  let fitFont = 0;
  let follow = true;
  const gridFixed = () => isSizeLocked() || isHeightHeld();
  const stream = createTerminalSocket(id, manageChrome, initialConnection);
  useTerminalReadiness(
    () => terminal,
    () => stream.accepting || !!userInput?.draftEnabled(),
  );
  const fontSize = $derived(terminalFont.size);
  const setFontSize = terminalFont.set;
  let modifiers = $state<Modifiers>({
    ctrl: false,
    alt: false,
    shift: false,
  });
  let shiftLocked = $state(false);
  let selection = $state("");
  let search: SearchAddon | undefined;
  let canFind = $state(false);
  let findResults = $state<TerminalFindResults | null>(null);
  let findReplayed = $state(false);
  let bufferType = $state<"normal" | "alternate">("normal");
  let scrollback = $state(10000);
  let findActive = false;
  function clearFind() {
    findActive = false;
    search?.clearDecorations();
    terminal?.clearSelection();
    // clearDecorations does not emit a result-reset event.
    findResults = null;
    findReplayed = false;
  }
  function find(
    query: string,
    options: TerminalFindOptions,
    previous: boolean,
    incremental = false,
  ) {
    if (!query) {
      clearFind();
      return;
    }
    if (
      !terminal ||
      !search ||
      stream.restoring ||
      terminalFindError(query, options.regex)
    )
      return;
    const wasActive = findActive;
    findActive = true;
    findReplayed = false;
    executeTerminalFind(
      terminal,
      search,
      query,
      options,
      previous,
      incremental,
      wasActive,
    );
  }
  let atBottom = $state(true);
  let bottomFrame = 0;
  let pasteResult = false;
  // Literal paste bypasses one-shot modifiers in xterm's onData callback.
  let pasting = false;
  let keyboardReopenAttempted = false;
  function anchorBottom(parent: HTMLElement) {
    terminal?.scrollToBottom();
    parent.scrollTop =
      stream.observing || gridFixed() ? parent.scrollHeight : 0;
    follow = true;
  }
  function safeFit() {
    const parent = getContainer();
    if (isVisible() && parent?.clientWidth > 0 && parent?.clientHeight > 0) {
      const wasFollowing = follow;
      const held =
        isHeightHeld() &&
        sized &&
        parent.offsetWidth === fitWidth &&
        terminal?.options.fontSize === fitFont;
      ({ sized, fitWidth, fitFont } = fitTerminalGrid(
        parent,
        terminal,
        renderer,
        stream.control,
        stream.observing,
        isSizeLocked(),
        held,
        sized,
        fitWidth,
        fitFont,
      ));
      if ((scrollOnFit || wasFollowing) && terminal) {
        anchorBottom(parent);
        scrollOnFit = false;
      }
      updateBottom();
    } else {
      sized = false;
    }
  }
  function updateBottom(userScrolled = false) {
    if (bottomFrame) {
      cancelAnimationFrame(bottomFrame);
      bottomFrame = 0;
    }
    const parent = getContainer();
    if (!terminal || !parent) return;
    const buffer = terminal.buffer.active;
    // Observers and locked grids scroll their host past the xterm viewport.
    const scrollsHost = stream.observing || gridFixed();
    atBottom =
      buffer.viewportY >= buffer.baseY &&
      (!scrollsHost ||
        parent.scrollTop + parent.clientHeight >= parent.scrollHeight - 1);
    // Output and host resizes can change the geometry without moving the
    // scroll position; only an actual user scroll changes the intent.
    if (userScrolled) follow = atBottom;
  }
  function scheduleUpdateBottom() {
    if (bottomFrame) return;
    bottomFrame = requestAnimationFrame(() => {
      bottomFrame = 0;
      updateBottom();
    });
  }
  function scrollToBottom() {
    scrollOnFit = true;
    follow = true;
    safeFit();
  }
  function releaseModifiers() {
    modifiers = { ctrl: false, alt: false, shift: shiftLocked };
  }
  function clearModifiers() {
    shiftLocked = false;
    modifiers = { ctrl: false, alt: false, shift: false };
  }
  function consumeInput(input: string) {
    const value = pasting ? input : modifiedInput(input, modifiers);
    releaseModifiers();
    return value;
  }
  function send(input: string) {
    pasteResult = stream.sendInput(consumeInput(input));
    return pasteResult;
  }

  $effect(() => {
    const value = fontSize;
    untrack(() => {
      if (!terminal) return;
      terminal.options.fontSize = value;
      const lockedGrid = isSizeLocked() && sized;
      safeFit();
      if (lockedGrid && follow) {
        requestAnimationFrame(() => {
          if (terminal && isSizeLocked() && follow) {
            anchorBottom(getContainer());
            updateBottom();
          }
        });
      }
    });
  });

  onMount(() => {
    if (initialConnection === "missing") return;
    const parent = getContainer();
    return mountTerminalWhenReady(
      parent,
      initialConnection === "moved",
      () => fontSize,
      mountTerminal,
    );

    function mountTerminal() {
      const view = createTerminalRenderer(parent, fontSize, {
        layout: safeFit,
        openLink: clipboard.openLink,
      });
      const term = view.term;
      renderer = view;
      terminal = term;
      view.setActive(cacheTier === "active");
      stream.setCacheTier(cacheTier);
      search = new SearchAddon({ highlightLimit: terminalFindLimit });
      term.loadAddon(search);
      canFind = true;
      scrollback = term.options.scrollback ?? 10000;
      bufferType = term.buffer.active.type;
      const resultsChanged = search.onDidChangeResults((results) => {
        if (findActive) {
          // The addon clears then reselects on its delayed output refresh.
          // xterm omits the second selection event for unchanged coordinates,
          // so read the completed search's selection rather than its clear.
          selection = term.getSelection();
          findResults = results;
        }
      });
      const bufferChanged = term.buffer.onBufferChange((buffer) => {
        clearFind();
        bufferType = buffer.type;
        // Replayed TUI entry/exit must not erase the full-replay notice.
        findReplayed = stream.restoring;
      });
      const attachment = stream.attach(term, {
        fit: safeFit,
        scrollToBottom,
        isVisible,
        copy: (text) => clipboard.copySelection(text),
        resetFind: () => {
          clearFind();
          findReplayed = true;
        },
        preserveViewport: () => findActive || !follow,
      });
      const detachInput = attachTerminalInput(term, parent, {
        userInput,
        clipboard,
        onData: (data, user) => {
          if (user && !pasting && isPointerHoverReport(data))
            stream.sendHover(data);
          else if (user) send(data);
          else stream.sendReply(data);
        },
      });
      const detachViewport = bindTerminalViewport(
        term,
        parent,
        () => (selection = term.getSelection()),
        () => updateBottom(true),
        scheduleUpdateBottom,
        () => {
          pasting = true;
          queueMicrotask(() => (pasting = false));
        },
      );
      const detachTouch = attachTouchGestures(term, parent, {
        hasSelection: () => Boolean(selection),
        keyboardDismissed: isKeyboardDismissed,
        hostScrolled: () => updateBottom(true),
      });
      safeFit();
      // A delayed font load must not take focus from sidebar controls.
      const sidebarFocused = document.activeElement?.closest("nav");
      if (!hasTouchInput() && isVisible() && isActive() && !sidebarFocused)
        term.focus();
      return () => {
        if (bottomFrame) {
          cancelAnimationFrame(bottomFrame);
          bottomFrame = 0;
        }
        view.dispose();
        detachTouch();
        detachInput();
        detachViewport();
        resultsChanged.dispose();
        bufferChanged.dispose();
        clearFind();
        search?.dispose();
        search = undefined;
        canFind = false;
        attachment.dispose();
        terminal = undefined;
        renderer = undefined;
        parent.classList.remove("observing");
        atBottom = true;
        follow = true;
        scrollOnFit = false;
      };
    }
  });

  return {
    tern: stream.tern,
    get surfaceOpened() {
      return stream.surfaceOpened;
    },
    get emulator() {
      return terminal;
    },
    resizeGrid(cols, rows) {
      if (!resizeTerminalGrid(terminal, stream.controlling, cols, rows))
        return false;
      updateBottom();
      return true;
    },
    get ready() {
      return !!terminal && stream.accepting;
    },
    get info() {
      return stream.info;
    },
    get connection() {
      return stream.connection;
    },
    get restoring() {
      return stream.restoring;
    },
    get drawn() {
      return stream.drawn;
    },
    get exitCode() {
      return stream.exitCode;
    },
    get fontSize() {
      return fontSize;
    },
    get modifiers() {
      return modifiers;
    },
    get shiftLocked() {
      return shiftLocked;
    },
    get error() {
      return stream.error;
    },
    get selection() {
      return selection;
    },
    get atBottom() {
      return atBottom;
    },
    get historyTruncated() {
      return stream.historyTruncated;
    },
    get control() {
      return stream.control;
    },
    get controlling() {
      return stream.controlling;
    },
    get clientId() {
      return stream.clientId;
    },
    get canFind() {
      return canFind;
    },
    get findResults() {
      return findResults;
    },
    get findReplayed() {
      return findReplayed;
    },
    get bufferType() {
      return bufferType;
    },
    get scrollback() {
      return scrollback;
    },
    findNext(query, options, incremental = false) {
      find(query, options, false, incremental);
    },
    findPrevious(query, options) {
      find(query, options, true);
    },
    clearFind,
    claim: stream.claim,
    submit(submissionId, text, enter, report) {
      if (!stream.submittable) return false;
      releaseModifiers();
      return stream.submit(submissionId, text, enter, report);
    },
    track: stream.track,
    untrack: stream.untrack,
    copySelection() {
      if (selection) clipboard.copySelection(selection, true);
    },
    clearSelection() {
      terminal?.clearSelection();
    },
    send,
    setFontSize,
    resetModifiers: clearModifiers,
    toggleModifier(key: keyof Modifiers) {
      if (key === "shift" && shiftLocked) {
        shiftLocked = false;
        modifiers = { ...modifiers, shift: false };
        return;
      }
      modifiers = { ...modifiers, [key]: !modifiers[key] };
    },
    lockModifier(key: "shift") {
      shiftLocked = true;
      modifiers = { ...modifiers, [key]: true };
    },
    paste(text: string) {
      if (!terminal || !stream.accepting) return false;
      pasteResult = false;
      releaseModifiers();
      pasting = true;
      try {
        terminal.paste(text);
      } finally {
        pasting = false;
      }
      return pasteResult;
    },
    keyboard(beforeOpen) {
      keyboardReopenAttempted = toggleTerminalKeyboard(
        terminal,
        isKeyboardDismissed,
        keyboardReopenAttempted,
        stream.claim,
        beforeOpen,
      );
    },
    clear() {
      clearFind();
      terminal?.clear();
    },
    dismissError: stream.dismissError,
    resync: stream.resync,
    reconnect: stream.reconnect,
    setCacheTier(tier: SessionCacheTier) {
      if (cacheTier === tier) return;
      const wasActive = cacheTier === "active";
      cacheTier = tier;
      renderer?.setActive(tier === "active");
      stream.setCacheTier(tier);
      if (tier === "active" && !wasActive) safeFit();
    },
    fit: safeFit,
    scrollToBottom,
    focus() {
      terminal?.focus();
    },
  };
}
