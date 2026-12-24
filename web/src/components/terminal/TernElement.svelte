<script lang="ts">
  import { Button } from "$lib/components/ui/button";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import IconShield from "~icons/tabler/shield";
  import { ListButton } from "$lib/components/ui/list-button";
  import {
    entries,
    fields,
    label,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import { gesture, type TernView } from "./tern-view";
  import type { Snippet } from "svelte";
  import TernChart from "./charts/TernChart.svelte";
  import {
    attachedQueue,
    duplicateStop,
    elementRole,
    elementClasses,
    flowLayout,
    flowClasses,
  } from "./omp-presentation";
  import TernContent from "./TernContent.svelte";
  import TernData from "./TernData.svelte";
  import TernDataButton from "./TernDataButton.svelte";
  import TernMedia from "./TernMedia.svelte";
  import TernMarkup from "./TernMarkup.svelte";
  import TernEditor from "./TernEditor.svelte";
  import IconCornerDownLeft from "~icons/tabler/corner-down-left";
  import IconEdit from "~icons/tabler/edit";
  import IconPlayerStopFilled from "~icons/tabler/player-stop-filled";
  import IconSend from "~icons/tabler/send";
  import TernQueuePreview from "./TernQueuePreview.svelte";
  import TernContextRail from "./TernContextRail.svelte";
  import TernIcon from "./TernIcon.svelte";
  import TernJobs from "./TernJobs.svelte";
  import TernJobSource from "./TernJobSource.svelte";
  import TernPanel from "./TernPanel.svelte";
  import TernReport from "./TernReport.svelte";
  import TernGitDiff from "./TernGitDiff.svelte";
  import TernGitTools from "./TernGitTools.svelte";
  import TernSteps from "./TernSteps.svelte";
  import TernUsage from "./TernUsage.svelte";
  import TernText from "./TernText.svelte";
  import TernWork from "./TernWork.svelte";

  let {
    node,
    view,
    tree,
  }: { node: TernNode; view: TernView; tree: Snippet<[TernNode]> } = $props();
  const k = $derived(node.kind);
  const p = $derived(node.props);
  const role = $derived(p.role);
  const actions = $derived(fields(p.actions));
  const clickable = $derived(!!actions.click || !!actions.dblclick);
  const disabled = $derived(!view.writable || !!p.disabled);
  const title = $derived(
    label(
      p.title ??
        p.aria ??
        (role === "omp.composer.fact" || role === "omp.working.label"
          ? (p.spans ?? p.text)
          : undefined),
    ) || undefined,
  );
  const name = $derived(
    label(p.aria ?? p.text ?? p.label ?? p.title ?? p.name ?? actions.click) ||
      k,
  );
  const horizontal = $derived(k === "row" || k === "status");
  const presentation = $derived(elementRole(role));
  const queue = $derived(role !== "omp.queue" && attachedQueue(node));
  const toolbarStop = $derived(
    role === "omp.composer.stop" &&
      node.parent?.props.role === "omp.composer.bar",
  );
  const gap = $derived(
    node.id === "main"
      ? "gap-4"
      : p.gap === "none"
        ? "gap-0"
        : p.gap === "lg"
          ? "gap-4"
          : p.gap === "md"
            ? "gap-3"
            : p.gap === "sm"
              ? "gap-2"
              : "gap-1",
  );
  const flow = $derived([
    "min-w-0",
    flowLayout(node) ?? ["flex", gap],
    presentation === "working"
      ? "flex-row items-center"
      : horizontal
        ? role === "omp.composer.model" ||
          role === "omp.composer.bar" ||
          role === "omp.composer.extras" ||
          role === "omp.queue.item"
          ? "flex-row"
          : "flex-row flex-wrap"
        : "flex-col",
    p.align === "center" || k === "status"
      ? "items-center"
      : p.align === "baseline"
        ? "items-baseline"
        : p.align === "start" && horizontal
          ? "items-start"
          : "",
    p.justify === "end" || presentation === "actions"
      ? "justify-end"
      : p.justify === "between"
        ? "justify-between"
        : p.justify === "center"
          ? "justify-center"
          : "",
    k === "status" && "text-xs text-muted-foreground",
    flowClasses(role),
  ]);

  function click(event: MouseEvent) {
    if (event.detail < 2) gesture(view, node);
  }
</script>

{#snippet descendants()}
  {#each node.children as child (child)}
    {#if child.props.role !== "omp.queue" || !attachedQueue(child)}
      {@render tree(child)}
    {/if}
  {/each}
{/snippet}

{#if !p.hidden && !p.folded && !duplicateStop(node)}
  {#if k === "el"}
    <TernMarkup {node} {view} {tree} />
  {:else}
    <div
      data-tern-region={node.parent?.parent === undefined ? node.id : undefined}
      data-id={node.id}
      data-role={typeof role === "string" ? role : undefined}
      data-tone={typeof p.tone === "string" ? p.tone : undefined}
      data-tern-settled={node.settled || undefined}
      data-tern-id={node.id}
      data-tern-kind={k}
      data-tern-role={typeof role === "string" ? role : undefined}
      class={[
        "min-w-0",
        role === "omp.composer.model" ? "max-w-1/2" : "max-w-full",
        (!!p.grow ||
          k === "editor" ||
          k === "input" ||
          role === "omp.jobs.tabs") &&
          "flex-1",
        role === "omp.job.widget.title" && "font-medium",
        role === "omp.job.widget.stat" && "text-muted-foreground",
        elementClasses(node),
        p.side === "right" && "ml-auto",
        k === "overlay" ||
        k === "toast" ||
        k === "picker" ||
        k === "prefs" ||
        node.parent?.id === "layer"
          ? "pointer-events-auto"
          : "",
      ]}
    >
      {#if k === "math" || k === "table" || k === "tree" || k === "json" || k === "buttons"}
        <TernData {node} {view} {tree} />
      {:else if k === "media" || k === "web" || k === "attachment" || k === "image"}
        <TernMedia {node} {view} {tree} />
      {:else if k === "doc"}
        <TernMarkup {node} {view} {tree} />
      {:else if k === "overlay" && role === "omp.overlay.jobs"}
        <TernJobs {node} {view} {tree} />
      {:else if k === "menu" && node.parent?.props.role === "omp.jobs.source"}
        <TernJobSource {node} {view} />
      {:else if k === "overlay" && (role === "omp.overlay.report" || role === "omp.overlay.usage")}
        <TernReport {node} {view} {tree} />
      {:else if k === "row" && role === "omp.app.git.tools"}
        <TernGitTools {node} {view} {tree} />
      {:else if k === "diff" && role === "omp.app.git.diff"}
        <TernGitDiff {node} />
      {:else if k === "meter" && role === "omp.composer.context"}
        <TernContextRail {node} {view} />
      {:else if k === "text" && node.parent?.props.role === "omp.queue.item" && !clickable}
        <TernQueuePreview value={p.spans ?? p.text} />
      {:else if k === "icon" && role === "omp.queue.icon.steering" && !clickable}
        <IconSend class="size-4" aria-hidden="true" />
      {:else if clickable && (toolbarStop || role === "omp.queue.edit" || (k === "kbd" && role === "omp.composer.send"))}
        <Button
          size="icon-touch-sm"
          variant={toolbarStop ? "outline" : "ghost"}
          {disabled}
          title={title || name}
          aria-label={title || name}
          onclick={click}
          ondblclick={() => gesture(view, node, true)}
        >
          {#if toolbarStop}
            <IconPlayerStopFilled aria-hidden="true" />
          {:else if role === "omp.queue.edit"}
            <IconEdit aria-hidden="true" />
          {:else}
            <span
              class="grid size-full place-items-center rounded-full bg-muted"
              ><IconCornerDownLeft aria-hidden="true" /></span
            >
          {/if}
        </Button>
      {:else if presentation === "stop" && clickable}
        <Button
          variant="outline"
          size="sm-touch"
          {disabled}
          {title}
          aria-label={title || name}
          onclick={click}
          ondblclick={() => gesture(view, node, true)}
        >
          {#if k === "row"}
            {#each node.children as child (child)}
              {#if !child.props.hidden && !child.props.folded}
                <span
                  class={child.kind === "kbd" ? "max-sm:hidden" : undefined}
                >
                  <TernContent node={child} active={view.active} />
                </span>
              {/if}
            {/each}
          {:else}
            <TernContent {node} active={view.active} />
          {/if}
        </Button>
      {:else if k === "row" || k === "col" || k === "status"}
        {#if clickable}
          <div class={[flow, "relative"]}>
            <ListButton
              class="absolute inset-0 h-full w-full"
              variant={role === "omp.composer.model" ? "content" : "row"}
              {disabled}
              {title}
              aria-label={title || name}
              onclick={click}
              ondblclick={() => gesture(view, node, true)}
            />
            {#each node.children as child (child)}
              <div
                class={[
                  "relative min-w-0 max-w-full",
                  role === "omp.composer.model" &&
                    (child.kind === "text" ? "truncate" : "shrink-0"),
                  !fields(child.props.actions).click &&
                    child.kind !== "button" &&
                    "pointer-events-none",
                ]}
              >
                {@render tree(child)}
              </div>
            {/each}
          </div>
        {:else if role === "omp.app.git.side"}
          <ScrollArea
            class="h-full"
            viewportClasses="max-h-[38cqh] overscroll-contain @4xl:max-h-full"
          >
            <div class={flow} {title}>{@render descendants()}</div>
          </ScrollArea>
        {:else if k === "row" && presentation === "usage"}
          <TernUsage {node} {tree} {view} />
        {:else if node.id === "main" || presentation === "transcript"}
          <div class={flow}><TernSteps {node} {view} {tree} /></div>
        {:else}
          <div class={flow} {title}>
            {#if queue}
              <div class="mb-1 border-b pb-1">
                <ScrollArea viewportClasses="max-h-28 overscroll-contain">
                  {@render tree(queue)}
                </ScrollArea>
              </div>
            {/if}
            {@render descendants()}
          </div>
        {/if}
      {:else if k === "card" || k === "section" || k === "tool" || k === "agent" || k === "checklist"}
        <TernWork {node} {view} {tree} />
      {:else if k === "chart"}
        <TernChart {node} {view} />
      {:else if k === "picker" || k === "prefs"}
        <TernPanel {node} {view}>{@render descendants()}</TernPanel>
      {:else if k === "overlay" || k === "toast"}
        <div class="surface-popup">
          <ScrollArea
            viewportClasses="max-h-[min(20rem,100cqh)] overscroll-contain"
          >
            <div class="flex flex-col gap-2 p-2">
              {#if p.title}<div class="font-semibold">{title}</div>{/if}
              {#if p.text || p.spans}<TernText value={p.text ?? p.spans} />{/if}
              {@render descendants()}
            </div>
          </ScrollArea>
        </div>
      {:else if k === "list"}
        {#snippet items()}
          {#if node.children.length}{@render descendants()}{:else}<TernText
              value={p.empty}
            />{/if}
        {/snippet}
        {#if node.parent?.parent?.props.role === "omp.context" || role === "omp.app.git.files"}
          <div class="flex flex-col gap-0.5">{@render items()}</div>
        {:else}
          <ScrollArea viewportClasses="max-h-72 overscroll-contain">
            <div class="flex flex-col gap-1">{@render items()}</div>
          </ScrollArea>
        {/if}
      {:else if k === "item"}
        {@const selected =
          node.parent?.props.selected === node.id || !!p.selected}
        <ListButton
          variant={presentation === "approval" ? "option" : "compact-row"}
          class={presentation === "approval"
            ? "flex min-h-11 w-full items-center sm:min-h-9"
            : undefined}
          aria-pressed={presentation === "approval" ? selected : undefined}
          {disabled}
          {title}
          aria-current={selected ? "true" : undefined}
          onclick={click}
          ondblclick={() => gesture(view, node, true)}
        >
          {#if p.icon}<TernIcon
              name={label(p.icon)}
            />{:else if presentation === "approval"}<IconShield
              class="mr-1.5 size-4 shrink-0 text-muted-foreground"
              aria-hidden="true"
            />{/if}
          <span
            class="flex min-w-0 grow flex-wrap items-baseline gap-x-2 text-sm wrap-anywhere"
          >
            <span class="min-w-0"><TernText value={p.label ?? p.text} /></span>
            {#if p.detail}<span class="text-xs text-muted-foreground"
                ><TernText value={p.detail} /></span
              >{/if}
          </span>
          {#if p.value != null}
            <span
              class="max-w-1/2 shrink-0 text-right text-xs wrap-anywhere text-muted-foreground tabular-nums"
              ><TernText value={p.value} /></span
            >
          {:else if selected}<TernIcon name="check" />{/if}
        </ListButton>
        {@render descendants()}
      {:else if k === "tabs"}
        <ScrollArea orientation="horizontal" class="max-w-full">
          <div class="flex gap-1 border-b">
            {#each entries(p.items).filter((tab) => !tab.hidden) as tab (tab.id)}
              {@const current = tab.id === (p.active ?? p.selected)}
              <ListButton
                variant="tab"
                title={label(tab.title) || undefined}
                aria-label={label(tab.aria) || undefined}
                disabled={disabled || !!tab.disabled}
                aria-current={current ? "true" : undefined}
                onclick={() => {
                  view.send(node, { ev: "select", item: tab.id });
                  view.focusTerminal();
                }}
              >
                <span class="flex items-center gap-1.5">
                  {#if tab.icon}<TernIcon name={label(tab.icon)} />{/if}
                  <span
                    class={[
                      "block py-1 whitespace-nowrap",
                      current
                        ? "font-semibold text-primary"
                        : "text-muted-foreground hover:text-foreground",
                    ]}><TernText value={tab.label ?? tab.id} /></span
                  >
                  {#if tab.badge}<span
                      class="text-xs text-muted-foreground tabular-nums"
                      >{label(tab.badge)}</span
                    >{/if}
                </span>
              </ListButton>
            {/each}
          </div>
        </ScrollArea>
        {@render descendants()}
      {:else if k === "input" || k === "editor"}
        <TernEditor {node} {view} />
      {:else if k === "button"}
        <TernDataButton
          props={p}
          group={node.parent?.kind === "buttons"
            ? node.parent.props
            : undefined}
          {disabled}
          onclick={click}
          ondblclick={() => gesture(view, node, true)}
        />
      {:else if clickable}
        {#if k === "icon"}
          <Button
            variant="ghost"
            size={role === "omp.user.tool" ? "icon-touch-sm" : "icon-sm"}
            {disabled}
            title={title ?? name}
            aria-label={name}
            onclick={click}
            ondblclick={() => gesture(view, node, true)}
            ><TernIcon name={label(p.name)} /></Button
          >
        {:else}
          <ListButton
            variant="row"
            class="w-full"
            {disabled}
            {title}
            aria-label={title || name}
            onclick={click}
            ondblclick={() => gesture(view, node, true)}
          >
            <TernContent {node} active={view.active} />
          </ListButton>
        {/if}
      {:else}
        <TernContent {node} active={view.active} />
      {/if}
    </div>
  {/if}
{/if}
