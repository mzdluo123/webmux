<script lang="ts">
  import { onDestroy, untrack } from "svelte";
  import CodeMarkdownPreview from "../code/CodeMarkdownPreview.svelte";
  import type { TernNode } from "../../hooks/terminal/tern-document.svelte";

  let {
    node,
    text,
    active,
  }: { node: TernNode; text: string; active: boolean } = $props();
  // Snapshots and replacements are already written. Only pace new suffixes,
  // and bound the delay even when the program appends a whole paragraph.
  let displayed = $state(untrack(() => text));
  let previous = untrack(() => displayed);
  const stream = $derived(node.props.stream === true);
  let frame: number | undefined;
  let last = 0;
  function stop() {
    if (frame !== undefined) cancelAnimationFrame(frame);
    frame = undefined;
  }
  onDestroy(stop);
  function advance(now: number) {
    frame = undefined;
    const elapsed = now - last;
    if (elapsed >= 24) {
      const pending = text.length - displayed.length;
      let end =
        displayed.length + Math.ceil(elapsed * Math.max(0.05, pending / 160));
      if (/^[\uDC00-\uDFFF]$/.test(text.charAt(end))) end++;
      displayed = text.slice(0, end);
      last = now;
    }
    if (displayed.length < text.length) frame = requestAnimationFrame(advance);
  }
  $effect(() => {
    const next = text;
    const animate =
      active &&
      stream &&
      !node.settled &&
      next.startsWith(previous) &&
      !matchMedia("(prefers-reduced-motion: reduce)").matches;
    previous = next;
    if (!animate) {
      stop();
      displayed = next;
    } else if (
      frame === undefined &&
      untrack(() => displayed.length) < next.length
    ) {
      last = performance.now();
      frame = requestAnimationFrame(advance);
    }
  });
</script>

<CodeMarkdownPreview
  variant="message"
  text={active && stream && !node.settled ? displayed : text}
  {active}
  streaming={stream ||
    (node.parent?.props.role === "omp.assistant" &&
      !node.parent.props.interrupted)}
/>
