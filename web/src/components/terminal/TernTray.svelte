<script lang="ts">
  import type { Snippet } from "svelte";
  import IconLayoutSidebarRightCollapse from "~icons/tabler/layout-sidebar-right-collapse";
  import IconListCheck from "~icons/tabler/list-check";
  import IconTerminal2 from "~icons/tabler/terminal-2";
  import IconX from "~icons/tabler/x";
  import { Button } from "$lib/components/ui/button";
  import * as Drawer from "$lib/components/ui/drawer";
  import * as Tabs from "$lib/components/ui/tabs";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import { m } from "$lib/paraglide/messages.js";
  import {
    entries,
    label,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import { gesture, type TernView } from "./tern-view";
  import type { projectTray, TrayRow } from "./tern-tray";
  import TernChecklist, { taskClosed } from "./TernChecklist.svelte";
  import TernText from "./TernText.svelte";
  import TernIcon from "./TernIcon.svelte";

  let {
    rows,
    tray,
    width,
    view,
    tree,
    inline,
    open = $bindable(),
    onexpand,
    oncollapse,
    onaction,
    onclear,
  }: {
    rows: TrayRow[];
    tray: ReturnType<typeof projectTray>;
    width: number;
    view: TernView;
    tree: Snippet<[TernNode]>;
    inline: boolean;
    open: boolean;
    onexpand: () => void;
    oncollapse: () => void;
    onaction: (row: TrayRow, action: "open" | "stop" | "retry") => void;
    onclear: () => void;
  } = $props();

  const labels = {
    failed: () => m.s3_tool_status_failed(),
    running: () => m.s1_status_running(),
    queued: () => m.tern_tray_queued(),
    done: () => m.tern_tray_done(),
    stopped: () => m.tern_tray_stopped(),
  };
  const colors = {
    failed: "text-destructive",
    running: "text-success",
    queued: "text-warning",
    done: "text-muted-foreground",
    stopped: "text-muted-foreground",
  };
  const counts = $derived.by(() => {
    const totals = { failed: 0, running: 0, queued: 0, done: 0, stopped: 0 };
    for (const row of rows) totals[row.status] += row.count;
    return totals;
  });
  const statusId = $props.id();
  const plan = $derived(tray.checklist?.props);
  const phases = $derived(entries(plan?.phases));
  const items = $derived(plan?.items ?? plan?.tasks);
  const progress = $derived.by(() => {
    let done = 0;
    let total = 0;
    function count(value: unknown) {
      for (const item of entries(value)) {
        total++;
        if (taskClosed(item)) done++;
      }
    }
    for (const phase of phases) count(phase.items);
    count(items);
    return { done, total };
  });
  const usage = $derived(tray.context || tray.usage);
  const title = $derived(plan || usage ? m.tern_center() : m.tern_tray_title());
  const sections = $derived([
    ...(plan ? ["plan"] : []),
    ...(rows.length ? ["jobs"] : []),
    ...(usage ? ["usage"] : []),
  ]);
  let selected = $state("");
  const section = $derived(
    sections.includes(selected) ? selected : sections[0]!,
  );
  function inspect(node: TernNode) {
    if (!inline) open = false;
    gesture(view, node);
  }
</script>

{#snippet checklist()}
  {#if plan}
    {@const heading = label(plan.title ?? plan.head)}
    <div class="flex flex-col gap-2">
      {#if inline || heading}
        <div
          class="flex items-center justify-between gap-2 text-sm font-medium"
        >
          <span>{heading || m.tern_plan()}</span>
          {#if progress.total && phases.length !== 1}<span
              class="shrink-0 text-xs text-muted-foreground tabular-nums"
              >{progress.done}/{progress.total}</span
            >{/if}
        </div>
      {/if}
      {#if progress.total}
        <progress
          class="h-1 w-full accent-success"
          value={progress.done}
          max={progress.total}
          aria-label={m.tern_plan()}
        ></progress>
      {/if}
      <TernChecklist {phases} {items} />
    </div>
  {/if}
{/snippet}

{#snippet jobs()}
  {#if inline || counts.done || counts.stopped}
    <div class="flex items-center gap-1">
      {#if inline}<span class="text-sm font-medium">{m.tern_tray_title()}</span
        >{/if}
      {#if counts.done || counts.stopped}
        <Button
          class="ml-auto"
          variant="quiet"
          size="sm-touch"
          onclick={onclear}>{m.tern_tray_clear()}</Button
        >
      {/if}
    </div>
  {/if}
  {#if tray.peek}<div class="min-w-0 py-2">{@render tree(tray.peek)}</div>{/if}
  <ul class="divide-y">
    {#each rows as row (row.key)}
      <li class="flex min-w-0 flex-col gap-1 py-2">
        <div class="flex items-start gap-2 text-sm">
          <span class={["mt-0.5", colors[row.status]]}
            ><TernIcon
              name={row.kind === "job" ? "terminal" : "agents"}
            /></span
          >
          <span class="min-w-0">{row.name}</span>
        </div>
        <div
          class="flex items-center justify-between gap-1 pl-6 text-xs text-muted-foreground tabular-nums"
        >
          <span class={colors[row.status]}>{labels[row.status]()}</span>
          {#if row.time}{@render tree(row.time)}{/if}
        </div>
        {#if row.summary}<div
            class="pl-6 text-xs whitespace-pre-wrap text-muted-foreground"
          >
            {row.summary}
          </div>{/if}
        {#if row.canOpen || row.canStop || row.canRetry}
          <div class="flex flex-wrap items-center gap-1 pl-4">
            {#if row.canOpen}
              <Button
                variant="ghost"
                size="sm-touch"
                aria-label={m.tern_tray_open({ name: row.name })}
                disabled={!view.writable}
                onclick={() => onaction(row, "open")}
                >{m.tern_tray_view()}</Button
              >
            {/if}
            {#if row.canStop}
              <Button
                variant="quiet"
                size="sm-touch"
                aria-label={m.tern_tray_stop({ name: row.name })}
                disabled={!view.writable}
                onclick={() => onaction(row, "stop")}
                >{m.s3_composer_stop()}</Button
              >
            {/if}
            {#if row.canRetry}
              <Button
                variant="ghost"
                size="sm-touch"
                aria-label={m.tern_tray_retry({ name: row.name })}
                disabled={!view.writable}
                onclick={() => onaction(row, "retry")}>{m.s3_retry()}</Button
              >
            {/if}
          </div>
        {/if}
      </li>
    {/each}
  </ul>
{/snippet}

{#snippet totals()}
  <div class="flex flex-col gap-2 text-xs tabular-nums">
    {#if inline}<span class="text-sm font-medium">{m.tern_usage()}</span>{/if}
    {#if tray.context}
      {@const meter = tray.context}
      <div class="flex items-center justify-between gap-2">
        <span class="text-muted-foreground">{m.s3_usage_context_used()}</span>
        <Button
          variant="ghost"
          size="sm-touch"
          title={label(meter.props.title)}
          disabled={!view.writable ||
            !!meter.props.disabled ||
            !meter.props.actions}
          onclick={() => inspect(meter)}
        >
          {#if meter.props.label}<TernText
              value={meter.props.label}
            />{:else if typeof meter.props.value === "number"}{Math.round(
              meter.props.value * 100,
            )}%{:else}{m.s3_usage_unknown()}{/if}
        </Button>
      </div>
      {#if meter.props.total}
        <div class="flex items-center justify-between gap-2">
          <span class="text-muted-foreground">{m.tern_window()}</span><TernText
            value={meter.props.total}
          />
        </div>
      {/if}
    {/if}
    {#if tray.usage}
      {@const cost = tray.usage}
      <div class="flex items-center justify-between gap-2">
        <span class="text-muted-foreground">{m.s3_usage_session_cost()}</span>
        <Button
          variant="ghost"
          size="sm-touch"
          title={label(cost.props.title)}
          disabled={!view.writable ||
            !!cost.props.disabled ||
            !cost.props.actions}
          onclick={() => inspect(cost)}
          ><TernText value={cost.props.text} /></Button
        >
      </div>
    {/if}
  </div>
{/snippet}

{#snippet trigger(props: Record<string, unknown>)}
  <Button
    {...props}
    variant="ghost"
    size="sm-touch"
    aria-label={title}
    aria-describedby={statusId}
    {title}
  >
    {m.tern_tasks()}
    <span id={statusId} class="flex items-center gap-3 tabular-nums">
      {#if progress.total}
        <span class="flex items-center gap-1">
          <IconListCheck aria-hidden="true" /><span class="sr-only"
            >{m.tern_plan()}</span
          >
          {progress.done}/{progress.total}
        </span>
      {/if}
      {#if rows.length}
        <span class="flex items-center gap-1">
          <IconTerminal2 aria-hidden="true" />
          {#if counts.failed}<span class="text-destructive"
              >{counts.failed} {labels.failed()}</span
            >{/if}
          {#if counts.running || counts.queued}
            <span class="text-success">{counts.running + counts.queued}</span>
          {:else if !counts.failed}
            <span>{counts.done + counts.stopped}</span>
          {/if}
          <span class="sr-only">
            {m.tern_tray_title()}
            {#if counts.running}{labels.running()} {counts.running}{/if}
            {#if counts.queued}{labels.queued()} {counts.queued}{/if}
            {#if counts.done}{labels.done()} {counts.done}{/if}
            {#if counts.stopped}{labels.stopped()} {counts.stopped}{/if}
          </span>
        </span>
      {/if}
    </span>
  </Button>
{/snippet}

{#if inline}
  <aside
    data-tern-tasks
    aria-label={title}
    class="absolute inset-y-0 right-0 z-10 flex w-64 flex-col gap-2 py-4 font-sans"
  >
    <div class="flex items-center justify-between px-4">
      <h2 class="text-sm font-semibold">{m.tern_center()}</h2>
      <Button
        variant="quiet"
        size="icon-touch-sm"
        title={m.tern_center_collapse()}
        aria-label={m.tern_center_collapse()}
        onclick={oncollapse}
      >
        <IconLayoutSidebarRightCollapse aria-hidden="true" />
      </Button>
    </div>
    <ScrollArea viewportClasses="overscroll-contain px-4 wrap-anywhere">
      <div class="divide-y">
        {#if plan}<section class="py-3">{@render checklist()}</section>{/if}
        {#if rows.length}<section class="py-3">{@render jobs()}</section>{/if}
        {#if usage}<section class="py-3">{@render totals()}</section>{/if}
      </div>
    </ScrollArea>
  </aside>
{:else if width >= 1200}
  <div class="absolute top-2 right-3 z-10">
    {@render trigger({ onclick: onexpand })}
  </div>
{:else}
  <Drawer.Root bind:open direction={width < 768 ? "bottom" : "right"}>
    <div class="ml-auto min-w-0 shrink-0">
      <Drawer.Trigger>
        {#snippet child({ props })}{@render trigger(props)}{/snippet}
      </Drawer.Trigger>
    </div>
    <Drawer.Content class={width >= 768 ? "max-w-sm" : undefined}>
      <div class="flex shrink-0 items-center justify-between px-4 py-2">
        <Drawer.Title>{title}</Drawer.Title>
        <Drawer.Close>
          {#snippet child({ props })}
            <Button
              {...props}
              size="icon-touch-sm"
              variant="ghost"
              aria-label={m.s4_close()}
              title={m.s4_close()}><IconX aria-hidden="true" /></Button
            >
          {/snippet}
        </Drawer.Close>
      </div>
      <Tabs.Root
        class="min-h-0"
        bind:value={() => section, (value) => (selected = value ?? "")}
      >
        {#if sections.length > 1}
          <Tabs.List variant="line" aria-label={title} class="mx-4 w-auto">
            {#if plan}<Tabs.Trigger value="plan">{m.tern_plan()}</Tabs.Trigger
              >{/if}
            {#if rows.length}<Tabs.Trigger value="jobs"
                >{m.tern_tray_title()}</Tabs.Trigger
              >{/if}
            {#if usage}<Tabs.Trigger value="usage"
                >{m.tern_usage()}</Tabs.Trigger
              >{/if}
          </Tabs.List>
        {/if}
        {#each sections as key (key)}
          <Tabs.Content value={key} class="flex min-h-0 flex-col">
            <ScrollArea
              viewportClasses="overscroll-contain px-4 pt-2 pb-4 wrap-anywhere"
              data-vaul-no-drag
            >
              {#if key === "plan"}{@render checklist()}{:else if key === "jobs"}{@render jobs()}{:else}{@render totals()}{/if}
            </ScrollArea>
          </Tabs.Content>
        {/each}
      </Tabs.Root>
    </Drawer.Content>
  </Drawer.Root>
{/if}
