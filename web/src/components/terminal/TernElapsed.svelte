<script lang="ts" module>
  export function shortDuration(ms: number) {
    if (ms < 1000) return `${Math.floor(ms)}ms`;
    if (ms < 60000) return `${(Math.floor(ms / 100) / 10).toFixed(1)}s`;
    return `${Math.floor(ms / 60000)}:${String(Math.floor(ms / 1000) % 60).padStart(2, "0")}`;
  }
</script>

<script lang="ts">
  import type { TernNode } from "../../hooks/terminal/tern-document.svelte";

  let {
    node,
    active,
    age,
    stopped,
  }: { node: TernNode; active: boolean; age: unknown; stopped?: unknown } =
    $props();
  let now = $state(performance.now());
  const duration = $derived(
    typeof stopped === "number"
      ? stopped
      : (typeof age === "number" ? age : 0) + Math.max(0, now - node.ageBase),
  );

  $effect(() => {
    if (!active || stopped != null) return;
    now = performance.now();
    const timer = window.setInterval(() => {
      now = performance.now();
    }, 100);
    return () => window.clearInterval(timer);
  });
</script>

<span class="font-mono text-xs text-muted-foreground tabular-nums"
  >{shortDuration(duration)}</span
>
