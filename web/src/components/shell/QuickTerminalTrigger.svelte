<script lang="ts">
  import type { ButtonVariant } from "$lib/components/ui/button";
  import { m } from "$lib/paraglide/messages.js";
  import { quickTerminalHint } from "../../domains/sessions/quick-terminal";
  import { quickTerminalShortcut } from "../../hooks/shared/quick-terminal.svelte";
  import { getShell } from "../../hooks/shared/shell.svelte";
  import TerminalButton from "../shared/TerminalButton.svelte";

  // The sidebar's standing entry for a login shell, also on its rail.
  let { variant }: { variant: ButtonVariant } = $props();
  const shell = getShell();
  const terminal = shell.quickTerminal;
</script>

<TerminalButton
  {variant}
  size="icon-touch"
  label={m.quick_terminal()}
  hint={quickTerminalHint(
    terminal.plan,
    shell.setup.value.cwd,
    quickTerminalShortcut.label,
  )}
  shortcut={quickTerminalShortcut.keys}
  busy={terminal.busy}
  disabled={terminal.plan.kind === "blocked"}
  onclick={terminal.run}
/>
