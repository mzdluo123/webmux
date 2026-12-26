<script lang="ts">
  import type { Snippet } from "svelte";
  import { createAttachmentKey } from "svelte/attachments";
  import IconArrowDown from "~icons/tabler/arrow-down";
  import { Button } from "$lib/components/ui/button";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import { m } from "$lib/paraglide/messages.js";
  import TernAnsi from "./TernAnsi.svelte";
  import { followTail } from "./TernShell.svelte";

  let {
    text,
    live,
    source,
    count = false,
  }: {
    text: string;
    live: boolean;
    source?: Snippet;
    count?: boolean;
  } = $props();

  let pinned = $state(true);
  let pane = $state<HTMLElement | null>(null);
  // The host can send a bounded tail, not a complete log. Never take its
  // length for a job total or infer throughput from successive snapshots.
  const lines = $derived.by(() => {
    let n = text && !text.endsWith("\n") ? 1 : 0;
    for (let i = text.indexOf("\n"); i >= 0; i = text.indexOf("\n", i + 1)) n++;
    return n;
  });

  const viewportProps = {
    [createAttachmentKey()]: (viewport: HTMLElement) =>
      followTail(viewport, (value) => (pinned = value)),
  };
</script>

<div class="surface-inset min-w-0 overflow-hidden">
  <div
    class="flex min-h-9 flex-wrap items-center gap-x-2 border-b px-3 text-xs text-muted-foreground"
  >
    {@render source?.()}
    {#if count}<span class="tabular-nums"
        >{m.tern_task_lines({ count: String(lines) })}</span
      >{/if}
    <div class="ml-auto">
      {#if !pinned}
        <Button
          variant="ghost"
          size="sm-touch"
          onclick={() => {
            if (pane) pane.scrollTop = pane.scrollHeight;
          }}
        >
          <IconArrowDown aria-hidden="true" />{m.tern_task_resume()}
        </Button>
      {:else if live}
        <span class="text-success">{m.tern_task_following()}</span>
      {/if}
    </div>
  </div>
  <ScrollArea
    bind:viewportRef={pane}
    type="auto"
    viewportClasses="max-h-[min(45dvh,32rem)] overscroll-contain p-3"
    {viewportProps}
  >
    <pre class="font-mono text-xs whitespace-pre-wrap sm:text-sm"><TernAnsi
        {text}
      /></pre>
  </ScrollArea>
</div>
