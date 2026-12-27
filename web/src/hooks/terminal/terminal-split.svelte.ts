import type { SessionInfo } from "../../contracts/schemas";
import {
  MAX_PANES,
  type SplitDirection,
} from "../../domains/terminal/terminal-layout";
import { runTerminalSplit } from "../../domains/terminal/terminal-page-keydown";
import { allowAutomaticInputFocus } from "../shared/input-focus";
import type { SplitPane } from "../shared/shell.svelte";

/** Starts login shells in new panes of a session page, one at a time. */
export function createTerminalSplit(page: {
  ids: () => readonly string[];
  active: () => string;
  source: (id: string) => SessionInfo | undefined;
  missing: (id: string) => boolean;
  /** The full creation form is open for a pane. */
  creating: () => boolean;
  mounted: () => boolean;
  onStart: (target: string) => void;
  onCreated: (
    session: SessionInfo,
    direction: SplitDirection,
    target: string,
  ) => Promise<void>;
  onError: (message: string) => void;
}) {
  let running = $state(false);
  const busy = $derived(running || page.creating());

  function split(direction: SplitDirection, target: string) {
    const source = page.source(target);
    const ids = page.ids();
    if (busy || ids.length >= MAX_PANES || !ids.includes(target) || !source)
      return;
    const origin = document.activeElement;
    void runTerminalSplit(source, direction, target, {
      isMounted: page.mounted,
      onStart: () => {
        running = true;
        page.onStart(target);
      },
      onCreated: (session, ...place) => {
        // A mounting terminal only takes focus nobody holds. Release it here
        // so the next keys reach the new shell, unless the user moved on.
        if (
          allowAutomaticInputFocus() &&
          document.activeElement === origin &&
          origin instanceof HTMLElement
        )
          origin.blur();
        return page.onCreated(session, ...place);
      },
      onError: page.onError,
      onFinally: () => (running = false),
    });
  }

  const pane: SplitPane = {
    get source() {
      return page.source(page.active());
    },
    get missing() {
      return page.missing(page.active());
    },
    get full() {
      return page.ids().length >= MAX_PANES;
    },
    get busy() {
      return busy;
    },
    split: () => split("horizontal", page.active()),
  };

  return {
    get busy() {
      return busy;
    },
    /** The focused pane, for the shell's quick terminal. */
    pane,
    split,
  };
}
