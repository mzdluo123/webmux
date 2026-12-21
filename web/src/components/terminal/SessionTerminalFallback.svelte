<script lang="ts">
  import { StripNotice } from "$lib/components/ui/strip-notice";
  import { m } from "$lib/paraglide/messages.js";
  import type { TerminalController } from "../../hooks/terminal/terminal.svelte";

  let { terminal }: { terminal: TerminalController } = $props();
  let fallback = $state(false);
  // A probe, mode switch or device query isn't visible ANSI output. Check
  // parsed cells, not escape bytes, and let a simultaneous surface open win.
  $effect(() => {
    const term = terminal.emulator;
    if (!term || terminal.surfaceOpened || terminal.restoring) return;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const check = () => {
      if (timer !== undefined) return;
      const buffer = term.buffer.active;
      for (let row = buffer.baseY; row < buffer.length; row++) {
        if (buffer.getLine(row)?.translateToString(true).trim()) {
          timer = setTimeout(() => (fallback = true), 300);
          break;
        }
      }
    };
    const subscription = term.onWriteParsed(check);
    check();
    return () => {
      subscription.dispose();
      clearTimeout(timer);
      fallback = false;
    };
  });
</script>

{#if fallback}
  <StripNotice>{m.s4_tern_fallback()}</StripNotice>
{/if}
