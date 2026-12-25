import {
  lineAt,
  offsetAtPoint,
  wordAt,
} from "../../domains/terminal/text-offset";
import { copyText } from "../../platform/clipboard";

interface Selection {
  /** The text it was made in; any change to the draft discards it. */
  text: string;
  anchor: number;
  head: number;
}

const mac = /Mac|iP/.test(navigator.platform);

/** Tern's native editing: the program owns the text, the terminal owns the
 * pointer selection. Typing over it first removes it with an `edit` event,
 * then travels to the PTY as usual.
 * https://docs.stencil.so/tern/protocol/input.html#native-editing */
export function createTernSelection(options: {
  text(): string;
  cursor(): number;
  /** Elements holding the text, in order. */
  parts(): readonly Element[];
  /** The program applies `edit` events to this field. */
  editable(): boolean;
  /** Keys sent to this target reach this field. */
  owns(target: EventTarget | null): boolean;
  edit(from: number, to: number, cursor: number): void;
}) {
  let selection = $state.raw<Selection>();
  let release: (() => void) | undefined;
  const range = $derived.by(() => {
    if (!selection || selection.text !== options.text()) return;
    const { anchor, head } = selection;
    if (anchor === head) return;
    return { from: Math.min(anchor, head), to: Math.max(anchor, head) };
  });

  const at = (event: MouseEvent) =>
    offsetAtPoint(
      options.parts(),
      options.text(),
      event.clientX,
      event.clientY,
    );

  function select(anchor: number, head: number) {
    selection = { text: options.text(), anchor, head };
  }

  function place(offset: number) {
    selection = undefined;
    if (options.editable() && offset !== options.cursor())
      options.edit(offset, offset, offset);
  }

  function remove() {
    const current = range;
    if (!current || !options.editable()) {
      selection = undefined;
      return false;
    }
    options.edit(current.from, current.to, current.from);
    selection = undefined;
    return true;
  }

  function press(event: MouseEvent) {
    release?.();
    const offset = at(event);
    if (event.detail > 1 && options.text()) {
      const { from, to } = (event.detail === 2 ? wordAt : lineAt)(
        options.text(),
        offset,
      );
      select(from, to);
      return;
    }
    const anchor = event.shiftKey
      ? range
        ? selection!.anchor
        : options.cursor()
      : offset;
    select(anchor, offset);
    const drag = (move: MouseEvent) => {
      if (move.buttons & 1) select(anchor, at(move));
      else release?.();
    };
    const up = () => {
      release?.();
      if (!range) place(offset);
    };
    release = () => {
      window.removeEventListener("mousemove", drag);
      window.removeEventListener("mouseup", up);
      release = undefined;
    };
    window.addEventListener("mousemove", drag);
    window.addEventListener("mouseup", up);
  }

  function consume(event: Event) {
    event.preventDefault();
    event.stopImmediatePropagation();
  }

  function keydown(event: KeyboardEvent) {
    if (!options.owns(event.target) || event.isComposing) return;
    const { key, shiftKey, altKey, ctrlKey, metaKey } = event;
    const command = mac ? metaKey && !ctrlKey : ctrlKey && !metaKey;
    const shortcut = command && !altKey ? key.toLowerCase() : "";
    if (shortcut === "a" && !shiftKey && options.editable() && options.text()) {
      select(0, options.text().length);
      consume(event);
      return;
    }
    if (!range) return;
    const { from, to } = range;
    if (shortcut === "c" || (shortcut === "x" && !shiftKey)) {
      void copyText(options.text().slice(from, to));
      if (shortcut === "x") remove();
      consume(event);
    } else if (shortcut === "v") {
      // The paste event follows a plain shortcut; the shifted one reads the
      // clipboard without it.
      if (shiftKey) remove();
    } else if (key === "Backspace" || key === "Delete") {
      if (remove()) consume(event);
    } else if (
      key.startsWith("Arrow") &&
      !(shiftKey || altKey || ctrlKey || metaKey)
    ) {
      const editable = options.editable();
      place(key === "ArrowLeft" || key === "ArrowUp" ? from : to);
      if (editable) consume(event);
    } else if (
      (key.length === 1 &&
        ((!ctrlKey && !metaKey && !altKey) ||
          event.getModifierState("AltGraph"))) ||
      (key === "Enter" && shiftKey)
    )
      remove();
    // The program acts on this key from its own caret, so the selection must
    // end here or later typing would replace it. IME keys keep it.
    else if (
      /^(Arrow.+|Home|End|Page.+|Escape|Tab|Enter)$/.test(key) ||
      (key.length === 1 && (ctrlKey || metaKey || altKey))
    )
      place(selection!.head);
  }

  // Dictation, IMEs and touch keyboards may never send a usable keydown.
  function input(event: InputEvent) {
    if (!range || !options.owns(event.target)) return;
    if (event.inputType.startsWith("delete")) {
      if (remove()) consume(event);
    } else if (event.inputType !== "insertLineBreak") remove();
  }
  function replace(event: Event) {
    if (range && options.owns(event.target)) remove();
  }

  $effect(() => {
    window.addEventListener("keydown", keydown, true);
    window.addEventListener("beforeinput", input, true);
    window.addEventListener("compositionstart", replace, true);
    window.addEventListener("paste", replace, true);
    return () => {
      release?.();
      window.removeEventListener("keydown", keydown, true);
      window.removeEventListener("beforeinput", input, true);
      window.removeEventListener("compositionstart", replace, true);
      window.removeEventListener("paste", replace, true);
    };
  });

  return {
    get range() {
      return range;
    },
    press,
    /** A tap places the caret; touch screens keep dragging for scrolling. */
    tap(event: MouseEvent) {
      place(at(event));
    },
  };
}
