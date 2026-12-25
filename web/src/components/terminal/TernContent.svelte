<script lang="ts">
  import { createAttachmentKey } from "svelte/attachments";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import { Badge } from "$lib/components/ui/badge";
  import IconCircleDashed from "~icons/tabler/circle-dashed";
  import {
    entries,
    fields,
    label,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import TernMarkdown from "./TernMarkdown.svelte";
  import { textClasses } from "./omp-presentation";
  import TranscriptRule from "../shared/TranscriptRule.svelte";
  import TernIcon from "./TernIcon.svelte";
  import TernAnsi from "./TernAnsi.svelte";
  import TernElapsed from "./TernElapsed.svelte";
  import TernShell, { followTail } from "./TernShell.svelte";
  import TernText from "./TernText.svelte";
  import { tone } from "./tern-view";
  import { keycaps, spokenKeys } from "../../domains/terminal/tern-keys";

  let { node, active }: { node: TernNode; active: boolean } = $props();
  const k = $derived(node.kind);
  const p = $derived(node.props);
  const text = $derived(label(p.text));
  const diff = $derived(
    Array.isArray(p.hunks)
      ? entries(p.hunks).flatMap((hunk) => [
          `@@ -${label(hunk.oldStart) || "1"} +${label(hunk.newStart) || "1"} @@`,
          ...(Array.isArray(hunk.lines) ? hunk.lines.map(label) : []),
        ])
      : text.split("\n"),
  );
  const body = $derived(p.spans ?? p.text ?? p.label);
  const preview = $derived(fields(p.preview).lines);
  const tail = { [createAttachmentKey()]: followTail };
  const follow = $derived(
    (k === "diff" && p.stream === true) || (k === "ansi" && p.follow === true),
  );
  const previewHeight = $derived(
    k === "ansi" &&
      typeof preview === "number" &&
      preview > 0 &&
      (node.parent?.collapsed || node.parent?.parent?.collapsed)
      ? `min(24rem, calc(${preview}lh + 1.5rem))`
      : "24rem",
  );
</script>

{#if k === "md"}
  <TernMarkdown {node} {text} {active} />
{:else if k === "shell"}
  <TernShell {node} />
{:else if k === "code" || k === "diff" || k === "ansi" || k === "rows"}
  <div class="surface-inset min-w-0 overflow-hidden font-mono text-xs">
    {#if p.path || p.lang}
      <div class="border-b px-3 py-1 text-muted-foreground">
        {label(p.path ?? p.lang)}
      </div>
    {/if}
    <ScrollArea
      viewportClasses="max-h-(--preview-height) overscroll-contain p-3"
      --preview-height={previewHeight}
      type="auto"
      viewportProps={follow ? tail : undefined}
    >
      {#if k === "diff"}
        {#each diff as line, index (index)}
          <div
            class={[
              "min-h-4 whitespace-pre-wrap",
              line.startsWith("+")
                ? "bg-success/10 text-success"
                : line.startsWith("-")
                  ? "bg-destructive/10 text-destructive"
                  : line.startsWith("@@")
                    ? "text-info"
                    : "",
            ]}
          >
            {line}
          </div>
        {/each}
      {:else if k === "rows" && Array.isArray(p.lines)}
        {#each p.lines as row, index (index)}
          {#if typeof row === "string"}<pre class="min-h-4"><TernAnsi
                text={row}
              /></pre>{/if}
        {/each}
      {:else}
        <pre class="whitespace-pre-wrap"><TernAnsi {text} /></pre>
      {/if}
    </ScrollArea>
  </div>
{:else if k === "kv"}
  <dl class="grid grid-cols-2 gap-x-3 gap-y-1 text-xs">
    {#each entries(p.items) as item (item)}
      <dt class="text-muted-foreground"><TernText value={item.k} /></dt>
      <dd><TernText value={item.v} /></dd>
    {/each}
  </dl>
{:else if k === "icon" && p.name === "model" && node.parent?.props.role === "omp.composer.model"}
  <IconCircleDashed class="size-4 text-muted-foreground" aria-hidden="true" />
{:else if k === "icon"}
  <TernIcon
    name={p.name === "chev" && node.parent?.props.role === "omp.composer.model"
      ? "chev-down"
      : label(p.name)}
  />
{:else if k === "rule"}
  {#if body}<TranscriptRule><TernText value={body} /></TranscriptRule>{:else}<hr
    />{/if}
{:else if k === "spacer"}
  <div
    class={p.size === "lg" ? "size-4" : p.size === "sm" ? "size-1" : "size-2"}
  ></div>
{:else if k === "badge"}
  <Badge
    variant={p.tone === "success"
      ? "success"
      : p.tone === "error"
        ? "destructive"
        : p.tone === "warning"
          ? "warning"
          : "secondary"}
  >
    <TernText value={body} />
  </Badge>
{:else if k === "kbd"}
  {@const caps = Array.isArray(p.keys) ? keycaps(p.keys) : [label(body)]}
  <span
    class="inline-flex items-center gap-1"
    role="img"
    aria-label={label(p.aria) || spokenKeys(caps)}
  >
    {#each caps as cap, index (index)}
      <kbd
        class="rounded-sm border bg-muted px-1 font-mono text-xs text-foreground"
        >{cap}</kbd
      >
    {/each}
  </span>
{:else if k === "spinner"}
  <span class="inline-flex items-center gap-2"
    ><span
      class={[
        "size-4 rounded-full border-2 border-current border-t-transparent",
        active && "motion-safe:animate-spin",
      ]}
    ></span><TernText value={body} /></span
  >
{:else if k === "elapsed"}
  <TernElapsed {node} {active} age={p.age} stopped={p.stopped} />
{:else if k === "rate"}
  {#if typeof p.value === "number"}
    <span class="font-mono text-xs text-muted-foreground tabular-nums"
      >{p.value.toFixed(1)}{#if typeof p.unit === "string"}
        {p.unit}{/if}</span
    >
  {/if}
{:else if k === "meter" && Array.isArray(p.parts) && p.parts.length}
  <div
    class="relative flex h-2.5 overflow-hidden rounded-full bg-muted"
    role="img"
    aria-label={label(p.aria ?? p.title ?? p.label) || k}
  >
    {#each entries(p.parts) as part (part)}
      {#if typeof part.value === "number" && part.value > 0}
        <span
          class={[
            "w-(--share) bg-current",
            part.token === "track"
              ? "text-muted-foreground/15"
              : tone(part.token),
            !!part.hatch && "opacity-40",
          ]}
          style:--share={`${Math.min(1, part.value) * 100}%`}
          title={label(part.label)}
        ></span>
      {/if}
    {/each}
    {#each entries(p.marks) as mark (mark)}
      {#if typeof mark.at === "number" && mark.at >= 0 && mark.at <= 1}
        <span
          class={[
            "absolute inset-y-0 left-(--at) w-0.5 bg-current",
            tone(mark.tone),
          ]}
          style:--at={`${mark.at * 100}%`}
          title={label(mark.title)}
        ></span>
      {/if}
    {/each}
  </div>
{:else if k === "meter" && node.parent?.props.role === "omp.usage.window" && typeof p.value === "number"}
  <div
    class="h-1.5 overflow-hidden rounded-full bg-muted-foreground/20"
    role="meter"
    aria-label={label(
      p.aria ?? p.title ?? node.parent.children[0]?.props.spans,
    ) || k}
    aria-valuemin="0"
    aria-valuemax="1"
    aria-valuenow={p.value}
  >
    <div
      class={[
        "h-full w-(--share) rounded-full bg-current",
        tone(p.tone) || "text-primary",
      ]}
      style:--share={`${Math.min(1, Math.max(0, p.value)) * 100}%`}
    ></div>
  </div>
{:else if k === "progress" || k === "meter"}
  {@const value = typeof p.value === "number" ? p.value : undefined}
  {@const thresholds = fields(p.thresholds)}
  <span
    class="flex min-w-0 items-center gap-2 text-xs tabular-nums text-muted-foreground"
  >
    <progress
      aria-label={label(p.title ?? p.label) || k}
      class={[
        "h-1 min-w-8 flex-1 overflow-hidden rounded-full",
        value !== undefined && value >= Number(thresholds.bad)
          ? "accent-destructive"
          : value !== undefined && value >= Number(thresholds.warn)
            ? "accent-warning"
            : "accent-primary",
      ]}
      max={typeof p.max === "number" ? p.max : 1}
      {value}
    ></progress>
    <span class="shrink-0 whitespace-nowrap"><TernText value={body} /></span>
  </span>
{:else if k === "effort"}
  <span class="flex items-center gap-1 font-medium text-primary"
    ><TernIcon name="sparkles" />{label(p.level)}</span
  >
{:else}
  <span
    class={[
      node.parent?.props.role === "omp.composer.model" ||
      p.role === "omp.composer.fact"
        ? "whitespace-nowrap"
        : "whitespace-pre-wrap",
      tone(p.tone),
      k === "shimmer" && active && "motion-safe:animate-pulse",
      k === "seg" && "items-center gap-1 text-xs",
      k === "seg" && (p.role === "omp.composer.fact" ? "flex" : "inline-flex"),
      textClasses(p.role),
    ]}
    >{#if p.icon}<TernIcon
        name={label(p.icon)}
      />{/if}{#if p.role === "omp.composer.fact" && p.icon}<span
        class="truncate @max-[5rem]:sr-only"><TernText value={body} /></span
      >{:else}<TernText value={body} />{/if}</span
  >
{/if}
