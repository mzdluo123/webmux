<script module lang="ts">
  import {
    entries,
    label,
    type Props,
  } from "../../hooks/terminal/tern-document.svelte";

  export function taskStatus(item: Props) {
    return item.done ? "done" : label(item.status ?? item.state);
  }

  export function taskClosed(item: Props) {
    const status = taskStatus(item);
    return status === "done" || status === "dropped";
  }
</script>

<script lang="ts">
  import IconChevronRight from "~icons/tabler/chevron-right";
  import IconCircle from "~icons/tabler/circle";
  import IconCircleCheck from "~icons/tabler/circle-check";
  import IconCircleDot from "~icons/tabler/circle-dot";
  import IconCircleMinus from "~icons/tabler/circle-minus";
  import IconAlertCircle from "~icons/tabler/alert-circle";
  import { m } from "$lib/paraglide/messages.js";
  import TernText from "./TernText.svelte";
  let { phases, items }: { phases: Props[]; items: unknown } = $props();
</script>

{#snippet tasks(value: unknown)}
  {#each entries(value) as item (item)}
    {@const status = taskStatus(item)}
    <div class="flex items-start gap-2 px-1 py-0.5 text-sm">
      <span class="mt-0.5 shrink-0 [&>svg]:size-4">
        {#if status === "done"}
          <IconCircleCheck
            class="text-success"
            aria-label={m.s3_status_completed()}
          />
        {:else if status === "active"}
          <IconCircleDot
            class="text-info"
            aria-label={m.s3_status_in_progress()}
          />
        {:else if status === "dropped"}
          <IconCircleMinus
            class="text-muted-foreground"
            aria-label={m.s3_tool_status_cancelled()}
          />
        {:else if status === "blocked"}
          <IconAlertCircle
            class="text-warning"
            aria-label={m.s3_status_blocked()}
          />
        {:else}
          <IconCircle
            class="text-muted-foreground"
            aria-label={status && status !== "pending"
              ? status
              : m.s3_status_todo()}
          />
        {/if}
      </span>
      <span class="min-w-0 grow wrap-anywhere">
        <span
          class={[
            status === "active" && "font-medium",
            taskClosed(item) && "text-muted-foreground line-through",
          ]}
        >
          <TernText
            value={item.text ?? item.label ?? item.title ?? item.content}
          />
        </span>
        {#if item.note}<span
            class={[
              "block text-xs",
              status === "blocked" ? "text-warning" : "text-muted-foreground",
            ]}><TernText value={item.note} /></span
          >{/if}
      </span>
    </div>
  {/each}
{/snippet}

{#each phases as phase (phase)}
  {@const rows = entries(phase.items)}
  {@const done = rows.filter(taskClosed).length}
  <details
    class="group/phase"
    open={phase.collapsed === undefined
      ? done !== rows.length
      : !phase.collapsed}
  >
    <summary
      class="flex min-h-7 cursor-pointer list-none items-center gap-2 rounded-sm px-1 font-semibold hover:bg-hover hover:text-primary focus-visible:ring-1 focus-visible:ring-ring [&::-webkit-details-marker]:hidden"
    >
      <IconChevronRight
        class="size-4 shrink-0 group-open/phase:rotate-90"
        aria-hidden="true"
      />
      <span class="min-w-0 grow wrap-anywhere"
        ><TernText value={phase.title} /></span
      >
      <span class="shrink-0 font-mono text-xs font-normal text-muted-foreground"
        >{done}/{rows.length}</span
      >
    </summary>
    {@render tasks(rows)}
  </details>
{/each}
{@render tasks(items)}
