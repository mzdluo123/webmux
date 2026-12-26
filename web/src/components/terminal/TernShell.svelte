<script lang="ts" module>
  // Only scroll this output pane, never the transcript or the page.
  export function followTail(
    pane: HTMLElement,
    changed?: (pinned: boolean) => void,
  ) {
    let pinned = true;
    let lastBottom = 0;
    function remember() {
      const bottom = pane.scrollHeight - pane.clientHeight;
      // A scroll event can arrive after the next chunk but before resize.
      const target = pinned ? Math.min(lastBottom, bottom) : bottom;
      pinned = target - pane.scrollTop <= 1;
      changed?.(pinned);
      return bottom;
    }
    const resize = new ResizeObserver(() => {
      if (!pane.clientHeight) return;
      lastBottom = remember();
      if (pinned) pane.scrollTop = lastBottom;
    });
    pane.addEventListener("scroll", remember, { passive: true });
    resize.observe(pane);
    if (pane.firstElementChild) resize.observe(pane.firstElementChild);
    return () => {
      pane.removeEventListener("scroll", remember);
      resize.disconnect();
    };
  }
</script>

<script lang="ts">
  import { createAttachmentKey } from "svelte/attachments";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import IconArrowRight from "~icons/tabler/arrow-right";
  import IconCheck from "~icons/tabler/check";
  import IconCircle from "~icons/tabler/circle";
  import IconPlayerSkipForward from "~icons/tabler/player-skip-forward";
  import IconX from "~icons/tabler/x";
  import { m } from "$lib/paraglide/messages.js";
  import {
    entries,
    fields,
    label,
    type Props,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import { shellContext } from "./omp-work";
  import TernAnsi from "./TernAnsi.svelte";
  import { shortDuration } from "./TernElapsed.svelte";

  let { node, detail = false }: { node: TernNode; detail?: boolean } = $props();
  const p = $derived(node.props);
  const presentation = $derived(fields(p.presentation));
  const layers = $derived(fields(fields(presentation.preferences).layers));
  const context = $derived(shellContext(node));
  const approval = $derived(context.approval);
  const rows = $derived(entries(presentation.rows));
  const compact = $derived(
    !detail &&
      node.parent?.parent?.kind === "tool" &&
      node.parent.parent.collapsed,
  );
  const preview = $derived(fields(p.preview).lines);
  const elapsed = $derived(fields(presentation.timeline).elapsedNs);
  const output = $derived(
    detail || context.output ? "" : label(presentation.output),
  );
  const showTime = $derived(
    !approval && typeof elapsed === "number" && elapsed > 0 && !context.time,
  );

  function status(state: unknown) {
    switch (state) {
      case "running":
        return {
          icon: IconArrowRight,
          title: m.s1_status_running(),
          color: "text-success",
        };
      case "ok":
        return {
          icon: IconCheck,
          title: m.s3_status_completed(),
          color: "text-success",
        };
      case "fail":
        return {
          icon: IconX,
          title: m.s3_tool_status_failed(),
          color: "text-destructive",
        };
      case "skipped":
        return {
          icon: IconPlayerSkipForward,
          title: m.s8_status_skipped(),
          color: "text-muted-foreground",
        };
      case "pending":
        return {
          icon: IconCircle,
          title: m.s3_tool_status_pending(),
          color: "text-muted-foreground",
        };
    }
  }

  function segmentClass(segment: Props, row: Props, hasActive: boolean) {
    const state = segment.state ?? row.state;
    if (segment.active)
      return "bg-success/15 font-semibold text-success underline decoration-2 underline-offset-2";
    if (state === "fail") return "text-destructive underline decoration-wavy";
    if (state === "skipped") return "text-muted-foreground line-through";
    if (
      state === "pending" ||
      hasActive ||
      (presentation.running && !(segment.active ?? row.active))
    )
      return "text-muted-foreground";
    const tokens = label(segment.style).split(" ");
    if (tokens.includes("badge") || tokens.includes("chip"))
      return "rounded-sm bg-muted font-semibold text-primary";
    if (tokens.includes("secret")) return "text-warning";
    if (layers.color === false) return "";
    if (tokens.includes("comment")) return "italic text-muted-foreground";
    if (tokens.includes("kw")) return "font-semibold text-primary";
    if (tokens.includes("var") || tokens.includes("num")) return "text-warning";
    if (tokens.includes("str") || tokens.includes("path"))
      return "text-success";
    if (tokens.includes("cmd") || tokens.includes("fn")) return "text-info";
    if (tokens.includes("op") || tokens.includes("flag"))
      return "font-semibold";
    return "";
  }

  let following = true;
  function followSteps(pane: HTMLElement) {
    function current() {
      return (
        pane.querySelector("mark") ??
        pane.querySelector('[aria-current="step"]')
      );
    }
    function visible(target: Element) {
      const bounds = pane.getBoundingClientRect();
      const step = target.getBoundingClientRect();
      return step.top < bounds.bottom && step.bottom > bounds.top;
    }
    function remember() {
      const step = current();
      following = step
        ? visible(step)
        : pane.scrollTop + pane.clientHeight >= pane.scrollHeight - 8;
    }
    pane.addEventListener("scroll", remember, { passive: true });
    if (rows.length && following && !approval) {
      const target = current();
      if (target && !visible(target)) {
        pane.scrollTop +=
          target.getBoundingClientRect().top -
          pane.getBoundingClientRect().top -
          pane.clientHeight / 3;
      }
    }
    return () => pane.removeEventListener("scroll", remember);
  }
</script>

<div
  class="min-w-0 overflow-hidden rounded-md border bg-muted/50 font-mono text-xs wrap-anywhere"
>
  {#if p.path || p.lang || p.cwd || showTime}
    <div
      class="flex flex-wrap items-center gap-x-2 border-b px-3 py-1 text-muted-foreground"
    >
      {label(p.path ?? p.lang)}
      {#if p.cwd}<span>{label(p.cwd)}</span>{/if}
      {#if showTime && typeof elapsed === "number"}<span
          class="ml-auto tabular-nums">{shortDuration(elapsed / 1e6)}</span
        >{/if}
    </div>
  {/if}
  <ScrollArea
    viewportClasses="max-h-(--steps-height) overscroll-contain py-2"
    --steps-height={compact && typeof preview === "number" && preview > 0
      ? `min(18rem, ${preview * 1.5 + 1}rem)`
      : "18rem"}
    viewportProps={{ [createAttachmentKey()]: followSteps }}
  >
    {#each rows as row, index (index)}
      {@const segments = entries(row.segments)}
      {@const hasActive = segments.some((segment) => segment.active)}
      {@const current = !approval && (row.active === true || hasActive)}
      {@const info = status(current ? "running" : row.state)}
      {#if approval && row.detail}
        <pre class="px-3 whitespace-pre-wrap">{label(row.detail)}</pre>
      {:else}
        <div
          aria-current={current ? "step" : undefined}
          class={[
            "flex min-h-5 items-start gap-2 border-l-2 px-2 py-0.5",
            current ? "border-success bg-success/10" : "border-transparent",
          ]}
        >
          {#if !approval}
            <span class="size-4 shrink-0">
              {#if info}
                <span
                  class={info.color}
                  role="img"
                  aria-label={info.title}
                  title={info.title}
                  ><info.icon aria-hidden="true" class="size-4" /></span
                >
              {/if}
            </span>
          {/if}
          <div
            class="min-w-0 flex-1 pl-(--indent)"
            style:--indent={`${typeof row.depth === "number" ? Math.min(6, Math.max(0, row.depth)) : 0}rem`}
          >
            <span class="whitespace-pre-wrap"
              >{#each segments as segment, i (i)}<svelte:element
                  this={segment.active ? "mark" : "span"}
                  class={segmentClass(segment, row, hasActive)}
                  title={label(segment.tip ?? segment.expanded) ||
                    (segment.state === "fail"
                      ? m.s3_tool_status_failed()
                      : undefined)}>{label(segment.text)}</svelte:element
                >{/each}</span
            >
            {#if row.meta}<span
                class={[
                  "ml-2 tabular-nums",
                  row.state === "fail"
                    ? "text-destructive"
                    : "text-muted-foreground",
                ]}>{label(row.meta)}</span
              >{/if}
            {#if row.detail && (!compact || !segments.length) && label(row.detail) !== segments
                  .map((s) => label(s.text))
                  .join("")}
              <div class="whitespace-pre-wrap text-muted-foreground">
                $ {label(row.detail)}
              </div>
            {/if}
          </div>
        </div>
      {/if}
    {:else}
      <pre class="px-3 whitespace-pre-wrap">{label(p.command ?? p.text)}</pre>
    {/each}
  </ScrollArea>
  {#if presentation.message}<div class="px-3 pb-2 text-warning">
      {label(presentation.message)}
    </div>{/if}
  {#if output}
    <div class="border-t bg-background">
      <ScrollArea
        type="auto"
        viewportClasses="max-h-48 overscroll-contain p-3"
        viewportProps={{ [createAttachmentKey()]: followTail }}
      >
        <pre class="whitespace-pre-wrap"><TernAnsi text={output} /></pre>
      </ScrollArea>
    </div>
  {/if}
</div>
