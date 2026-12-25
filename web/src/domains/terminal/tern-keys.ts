// Key names travel raw ("escape", "ctrl"). Tern draws the same keycaps on
// every platform: https://docs.stencil.so/tern/elements/data.html#kbd
const caps = new Map([
  ["ctrl", "⌃"],
  ["control", "⌃"],
  ["alt", "⌥"],
  ["option", "⌥"],
  ["opt", "⌥"],
  ["shift", "⇧"],
  ["cmd", "⌘"],
  ["command", "⌘"],
  ["meta", "⌘"],
  ["super", "⌘"],
  ["win", "⌘"],
  ["enter", "⏎"],
  ["return", "⏎"],
  ["esc", "esc"],
  ["escape", "esc"],
  ["tab", "⇥"],
  ["backspace", "⌫"],
  ["delete", "⌦"],
  ["del", "⌦"],
  ["space", "space"],
  ["up", "↑"],
  ["down", "↓"],
  ["left", "←"],
  ["right", "→"],
  ["pageup", "⇞"],
  ["pagedown", "⇟"],
  ["home", "↖"],
  ["end", "↘"],
]);

const spoken = new Map([
  ["⌃", "Control"],
  ["⌥", "Option"],
  ["⇧", "Shift"],
  ["⌘", "Command"],
  ["⏎", "Return"],
  ["esc", "Escape"],
]);

export function keycaps(keys: unknown): string[] {
  if (!Array.isArray(keys)) return [];
  return keys
    .filter((key): key is string => typeof key === "string" && key !== "")
    .map(
      (key) =>
        caps.get(key.toLowerCase()) ??
        (key.length === 1 || /^f\d+$/i.test(key) ? key.toUpperCase() : key),
    );
}

export function spokenKeys(keycaps: string[]) {
  return keycaps.map((cap) => spoken.get(cap) ?? cap).join(" ");
}
