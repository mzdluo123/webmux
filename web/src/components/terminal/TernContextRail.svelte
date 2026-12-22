<script lang="ts">
  import IconFocus from "~icons/tabler/focus";
  import IconWand from "~icons/tabler/wand";
  import { ListButton } from "$lib/components/ui/list-button";
  import { m } from "$lib/paraglide/messages.js";
  import {
    entries,
    fields,
    label,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import { gesture, tone, type TernView } from "./tern-view";
  import TernText from "./TernText.svelte";

  let { node, view }: { node: TernNode; view: TernView } = $props();
  const p = $derived(node.props);
  const share = $derived(
    typeof p.value === "number" ? Math.min(1, Math.max(0, p.value)) : undefined,
  );
  const marks = $derived(entries(p.marks));
  const parts = $derived(entries(p.parts));
  const title = $derived(label(p.title ?? p.aria) || m.s3_usage_context());
  const critical = $derived(
    share !== undefined && share >= Number(fields(p.thresholds).bad),
  );
  // Keep the label anchored to the fill. Lift it above nearby ticks or the
  // window size instead of moving a threshold away from its actual position.
  const crowded = $derived.by(() => {
    const at = share;
    return (
      at !== undefined &&
      (at >= 0.9 ||
        marks.some(
          (mark) =>
            typeof mark.at === "number" && Math.abs(mark.at - at) < 0.09,
        ))
    );
  });
</script>

<ListButton
  variant="content"
  class="group/rail relative block h-full w-full cursor-pointer disabled:cursor-default"
  disabled={!view.writable || !!p.disabled || !fields(p.actions).click}
  aria-label={title}
  {title}
  onclick={() => gesture(view, node)}
>
  <span
    class="absolute inset-x-0 bottom-1 flex h-px bg-muted-foreground/25 group-hover/rail:h-0.5 group-focus-visible/rail:h-0.5"
    style:--share={`${(share ?? 0) * 100}%`}
  >
    {#if share !== undefined}
      {#if parts.length}
        {#each parts as part (part)}
          {#if typeof part.value === "number" && part.value > 0}
            <span
              class={[
                "w-(--part) bg-current",
                critical ? "text-destructive" : tone(part.token),
                !!part.hatch && "opacity-40",
              ]}
              style:--part={`${Math.min(1, part.value) * 100}%`}
            ></span>
          {/if}
        {/each}
      {:else}
        <span
          class={[
            "w-(--share)",
            critical ? "bg-destructive" : "bg-foreground/55",
          ]}
        ></span>
      {/if}
      <span
        class={[
          "absolute left-(--share) -translate-x-1/2 whitespace-nowrap",
          crowded ? "bottom-4" : "bottom-0.5",
          critical && "text-destructive",
        ]}
      >
        {#if p.label}<TernText value={p.label} />{:else}{Math.round(
            share * 100,
          )}%{/if}
      </span>
    {/if}
    {#each marks as mark (mark)}
      {#if typeof mark.at === "number" && mark.at >= 0 && mark.at <= 1}
        <span
          title={label(mark.title)}
          class={[
            "absolute -bottom-1 left-(--at) h-2 w-px bg-current",
            tone(mark.tone),
          ]}
          style:--at={`${mark.at * 100}%`}
        >
          {#if mark.icon === "context.speculation"}<IconFocus
              class="absolute bottom-full left-1/2 size-3 -translate-x-1/2"
              aria-hidden="true"
            />
          {:else if mark.icon === "context.compaction"}<IconWand
              class="absolute bottom-full left-1/2 size-3 -translate-x-1/2"
              aria-hidden="true"
            />{/if}
        </span>
      {/if}
    {/each}
    {#if p.total}<span
        class="absolute right-0 bottom-0.5 whitespace-nowrap @max-sm:-right-2"
        ><TernText value={p.total} /></span
      >{/if}
  </span>
</ListButton>
