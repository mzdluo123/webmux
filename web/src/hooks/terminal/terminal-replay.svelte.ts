import type { Terminal } from "@xterm/xterm";
import type { StreamPosition } from "../../contracts/schemas";
import { createOutputBudget } from "../../domains/terminal/terminal-output";
import {
  resolveAppendOverlap,
  trimOverlapChunk,
} from "../../domains/terminal/terminal-protocol";
import { attachTerminalGraphics } from "./terminal-graphics";
import type { TerminalSocketView } from "./terminal-socket-view";
import { restoreTerminalSnapshot } from "./terminal-sync";

// Resume coordinates describe bytes accepted by this xterm, not the last
// position announced by the server. A reset commits only with its payload.
export class TerminalReplay {
  generation = $state<string>();
  synced = $state(false);
  restoring = $state(false);
  drawn = $state<string>();
  historyTruncated = $state(false);
  offset = 0;
  replaying = false;

  constructor(connecting: boolean) {
    this.restoring = connecting;
  }

  overlap(position: StreamPosition) {
    return resolveAppendOverlap(
      this.synced,
      this.generation,
      this.offset,
      position,
    );
  }

  attach(
    term: Terminal,
    view: TerminalSocketView,
    options: {
      currentRun(): string | undefined;
      requestReset: () => void;
      reply(text: string): void;
    },
  ) {
    this.replaying = false;
    let disposed = false;
    let stale = false;
    let restoreFrame = 0;
    let restoreVersion = 0;
    let resetPosition: StreamPosition | undefined;
    let appending = false;
    let skipOverlap = 0;
    const graphics = attachTerminalGraphics(term, (text) => {
      if (!this.replaying) options.reply(text);
    });
    const writeOutput = (data: Uint8Array, parsed: () => void) => {
      if (graphics) graphics.write(data, parsed);
      else term.write(data, parsed);
    };
    const output = createOutputBudget(writeOutput, options.requestReset);

    return {
      get stale() {
        return stale;
      },
      invalidate: () => {
        this.synced = false;
        stale = false;
      },
      position: (position: StreamPosition) => {
        this.historyTruncated = position.truncated;
        resetPosition = undefined;
        appending = false;
        skipOverlap = 0;
        if (position.mode === "reset") {
          resetPosition = position;
          return;
        }
        const decision = this.overlap(position);
        if (!decision.accept) {
          this.synced = false;
          this.restoring = true;
          options.requestReset();
          return;
        }
        skipOverlap = decision.skipBytes;
        output.replay();
        stale = false;
        this.restoring = false;
        appending = decision.hasTail;
        if (!appending && !view.preserveViewport()) view.scrollToBottom();
      },
      reset: (payload: Uint8Array) => {
        const position = resetPosition;
        resetPosition = undefined;
        stale = document.hidden;
        if (stale) return;
        output.replay();
        const releaseGraphics = graphics?.reset();
        const version = ++restoreVersion;
        cancelAnimationFrame(restoreFrame);
        restoreTerminalSnapshot(
          {
            term,
            graphics,
            writeOutput,
            resetFind: () => view.resetFind(),
            scrollToBottom: () => view.scrollToBottom(),
            isDisposed: () => disposed,
            isCurrent: (v) => v === restoreVersion,
            setReplaying: (v) => (this.replaying = v),
            setRestoring: (v) => (this.restoring = v),
            setDrawn: (v) => (this.drawn = v),
            isRecovering: () => output.recovering,
          },
          payload,
          position?.generation ?? options.currentRun(),
          version,
          releaseGraphics,
          (id) => (restoreFrame = id),
        );
        this.synced = !!position;
        this.generation = position?.generation;
        this.offset = position?.end ?? 0;
      },
      write: (payload: Uint8Array) => {
        if (stale) return;
        const { slice, remainingSkip } = trimOverlapChunk(payload, skipOverlap);
        skipOverlap = remainingSkip;
        if (!slice) return;
        const viewportY =
          appending && view.preserveViewport()
            ? term.buffer.active.viewportY
            : undefined;
        if (!output.write(slice)) {
          stale = true;
          this.restoring = true;
          return;
        }
        this.offset += slice.length;
        const run = this.generation ?? options.currentRun();
        if (run && this.drawn !== run) this.drawn = run;
        if (appending) {
          appending = false;
          term.write("", () => {
            if (disposed) return;
            if (viewportY !== undefined) term.scrollToLine(viewportY);
            else if (!view.preserveViewport()) view.scrollToBottom();
          });
        }
      },
      dispose: () => {
        disposed = true;
        cancelAnimationFrame(restoreFrame);
        graphics?.dispose();
        output.dispose();
        this.synced = false;
      },
    };
  }
}
