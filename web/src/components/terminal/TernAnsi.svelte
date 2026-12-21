<script lang="ts">
  import { ternAnsi } from "../../domains/terminal/tern-ansi";
  let { text }: { text: string } = $props();
  const runs = $derived(ternAnsi(text));
</script>

{#each runs as run (run.start)}
  {@const s = run.style}
  <span
    class="tern-ansi"
    class:font-semibold={s.bold}
    class:opacity-70={s.dim}
    class:italic={s.italic}
    class:underline={s.underline}
    class:line-through={s.strike}
    style:--ansi-fg={s.inverse ? (s.bg ?? "var(--background)") : s.fg}
    style:--ansi-bg={s.inverse ? (s.fg ?? "var(--foreground)") : s.bg}
    >{run.text}</span
  >
{/each}

<style>
  .tern-ansi {
    color: var(--ansi-fg, inherit);
    background-color: var(--ansi-bg, transparent);
  }
</style>
