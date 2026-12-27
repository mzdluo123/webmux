<script lang="ts">
  import IconArrowsExchange from "~icons/tabler/arrows-exchange";
  import { Button, type ButtonSize } from "$lib/components/ui/button";
  import { m } from "$lib/paraglide/messages.js";
  import {
    findSessionSwitcher,
    sessionSwitcherShortcut,
  } from "../../hooks/shared/session-switcher";

  let { size, class: className }: { size: ButtonSize; class?: string } =
    $props();
  const open = findSessionSwitcher();
</script>

{#if open}
  <Button
    variant="ghost"
    {size}
    class={className}
    aria-label={m.s1_quick_switch_session()}
    aria-haspopup="dialog"
    aria-keyshortcuts={sessionSwitcherShortcut.keys}
    title={m.s1_quick_switch_session_shortcut({
      shortcut: sessionSwitcherShortcut.label,
    })}
    onclick={(event) => open(event.currentTarget)}
  >
    <IconArrowsExchange aria-hidden="true" />
  </Button>
{/if}
