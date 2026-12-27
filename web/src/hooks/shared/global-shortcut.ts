const apple = /Macintosh|iPhone|iPad/.test(navigator.userAgent);

/** An application-wide chord: ⌘ and a letter, or Ctrl+Alt elsewhere. */
export interface GlobalShortcut {
  letter: string;
  /** For `aria-keyshortcuts`. */
  keys: string;
  label: string;
}

export function globalShortcut(letter: string): GlobalShortcut {
  const name = letter.toUpperCase();
  return {
    letter,
    keys: apple ? `Meta+${name}` : `Control+Alt+${name}`,
    label: apple ? `⌘ ${name}` : `Ctrl + Alt + ${name}`,
  };
}

function matches(event: KeyboardEvent, letter: string) {
  return (
    !event.repeat &&
    !event.isComposing &&
    event.keyCode !== 229 &&
    !event.getModifierState("AltGraph") &&
    !event.shiftKey &&
    event.key.toLowerCase() === letter &&
    (apple
      ? event.metaKey && !event.ctrlKey && !event.altKey
      : event.ctrlKey && event.altKey && !event.metaKey)
  );
}

/** Capture a global shortcut without stealing keys from an open overlay. */
export function watchGlobalShortcut(
  { letter }: GlobalShortcut,
  available: () => boolean,
  run: () => void,
) {
  const shortcut = (event: KeyboardEvent) => {
    if (
      !available() ||
      !matches(event, letter) ||
      document.querySelector(
        '[role="dialog"][data-state="open"], [role="alertdialog"][data-state="open"], [role="menu"][data-state="open"], dialog[open]',
      )
    )
      return;
    // xterm and the pane shortcuts must never receive this chord.
    event.preventDefault();
    event.stopPropagation();
    run();
  };
  window.addEventListener("keydown", shortcut, true);
  return () => window.removeEventListener("keydown", shortcut, true);
}
