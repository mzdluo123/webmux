<script lang="ts">
  import type { Snippet } from "svelte";
  import { MediaQuery } from "svelte/reactivity";
  import IconEye from "~icons/tabler/eye";
  import IconStop from "~icons/tabler/player-stop-filled";
  import IconRefresh from "~icons/tabler/refresh";
  import { Button } from "$lib/components/ui/button";
  import * as Drawer from "$lib/components/ui/drawer";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import { m } from "$lib/paraglide/messages.js";
  import type { TernNode } from "../../hooks/terminal/tern-document.svelte";
  import type { TrayRow } from "./tern-tray";
  import TernIcon from "./TernIcon.svelte";

  type Action = "open" | "stop" | "retry";
  let {
    rows,
    open = $bindable(),
    show,
    writable,
    onaction,
    onclear,
    onrestore,
    tree,
    peek,
  }: {
    rows: TrayRow[];
    open: boolean;
    show: boolean;
    writable: boolean;
    onaction: (row: TrayRow, action: Action) => void;
    onclear: () => void;
    onrestore: (trigger: HTMLElement | null) => void;
    tree: Snippet<[TernNode]>;
    peek?: TernNode;
  } = $props();

  const phone = new MediaQuery("(max-width: 639px)");
  const countsId = $props.id();
  const states = ["failed", "running", "queued", "done", "stopped"] as const;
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
    done: "text-success",
    stopped: "text-muted-foreground",
  };
  const counts = $derived.by(() => {
    const totals = { failed: 0, running: 0, queued: 0, done: 0, stopped: 0 };
    for (const row of rows) totals[row.status] += row.count;
    return totals;
  });

  const current = $derived(
    rows.find(
      (row) =>
        row.kind === "job" &&
        row.status === "running" &&
        row.count &&
        row.canOpen,
    ),
  );

  function shortcuts(panel: HTMLElement) {
    function keydown(event: KeyboardEvent) {
      if (
        !open ||
        event.key !== "Escape" ||
        event.isComposing ||
        event.defaultPrevented
      )
        return;
      event.preventDefault();
      event.stopPropagation();
      const trigger = panel.querySelector<HTMLButtonElement>(
        "button[aria-expanded]",
      );
      trigger?.focus();
      open = false;
      onrestore(trigger);
    }
    panel.addEventListener("keydown", keydown);
    return () => panel.removeEventListener("keydown", keydown);
  }
</script>

{#snippet summary(props: Record<string, unknown>)}
  <Button
    {...props}
    variant="ghost"
    size="sm-touch"
    class="min-w-0 flex-1"
    aria-expanded={open}
    aria-label={open ? m.tern_tray_collapse() : m.tern_tray_title()}
    aria-describedby={countsId}
  >
    <TernIcon name="terminal" />
    <span class="truncate">{m.tern_tray_title()}</span>
    <!-- Wrap whole counts below the visible line, least urgent first. -->
    <span
      id={countsId}
      class="flex h-4 min-w-0 flex-1 flex-wrap gap-x-2 overflow-hidden text-xs tabular-nums"
    >
      {#each states as status (status)}
        {#if counts[status]}
          <span class={colors[status]}>{counts[status]} {labels[status]()}</span
          >
        {/if}
      {/each}
    </span>
    <TernIcon name={open ? "chev-down" : "chev-up"} />
  </Button>
{/snippet}

{#snippet clear()}
  {#if counts.done || counts.stopped}
    <Button variant="quiet" size="sm-touch" onclick={onclear}>
      {m.tern_tray_clear()}
    </Button>
  {/if}
{/snippet}

{#snippet action(row: TrayRow, act: Action, title: string)}
  <Button
    variant="ghost"
    size="sm-touch"
    aria-label={title}
    {title}
    disabled={!writable}
    onclick={() => onaction(row, act)}
  >
    {#if act === "open"}
      <IconEye class="max-sm:hidden" aria-hidden="true" />{m.tern_tray_view()}
    {:else if act === "stop"}
      <IconStop
        class="max-sm:hidden"
        aria-hidden="true"
      />{m.s3_composer_stop()}
    {:else}
      <IconRefresh class="max-sm:hidden" aria-hidden="true" />{m.s3_retry()}
    {/if}
  </Button>
{/snippet}

{#snippet list()}
  <ScrollArea
    viewportClasses="@container overscroll-contain px-3 pb-2 wrap-anywhere max-sm:px-4"
    data-vaul-no-drag
  >
    {#if peek}
      <div class="min-w-0 border-b py-2">{@render tree(peek)}</div>
    {/if}
    <ul
      class="divide-y @md:grid @md:grid-cols-[auto_auto_minmax(0,1fr)_auto_auto] @md:gap-x-2"
    >
      {#each rows as row (row.key)}
        <li
          class="grid grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-x-2 gap-y-1 py-2 @md:col-span-full @md:grid-cols-subgrid"
        >
          <TernIcon name={row.kind === "job" ? "terminal" : "agents"} />
          <div class="flex min-w-0 flex-wrap items-center gap-x-2 @md:contents">
            <span class={["text-xs", colors[row.status]]}>
              {labels[row.status]()}
            </span>
            <div class="order-first min-w-0 text-sm font-medium @md:order-none">
              {row.name}
            </div>
            <div
              class="min-w-0 text-xs text-muted-foreground tabular-nums @md:text-right"
            >
              {#if row.time}{@render tree(row.time)}{/if}
            </div>
          </div>
          <div class="row-span-2 flex justify-end @md:row-span-1">
            {#if row.canOpen}
              {@render action(
                row,
                "open",
                m.tern_tray_open({ name: row.name }),
              )}
            {/if}
            {#if row.canStop}
              {@render action(
                row,
                "stop",
                m.tern_tray_stop({ name: row.name }),
              )}
            {/if}
            {#if row.canRetry}
              {@render action(
                row,
                "retry",
                m.tern_tray_retry({ name: row.name }),
              )}
            {/if}
          </div>
          {#if row.summary}
            <div
              class="col-start-2 min-w-0 text-xs text-muted-foreground @md:col-start-3"
            >
              {row.summary}
            </div>
          {/if}
        </li>
      {/each}
    </ul>
  </ScrollArea>
{/snippet}

{#if show || open}
  {#if !open && current}
    {@const job = current}
    <Button
      variant="ghost"
      size="sm-touch"
      class="w-full min-w-0"
      aria-label={m.tern_tray_open({ name: job.name })}
      title={[job.name, job.summary].filter(Boolean).join(" · ")}
      disabled={!writable}
      onclick={() => onaction(job, "open")}
    >
      <span class="size-2 shrink-0 rounded-full bg-success"></span>
      <span class="max-w-1/2 truncate">{job.name}</span>
      <span
        class="min-w-0 flex-1 truncate text-left text-xs text-muted-foreground"
        >{job.summary}</span
      >
      {#if job.time}{@render tree(job.time)}{/if}
    </Button>
  {/if}
  {#if phone.current}
    <Drawer.Root bind:open>
      <div class="flex min-w-0">
        <Drawer.Trigger>
          {#snippet child({ props })}{@render summary(props)}{/snippet}
        </Drawer.Trigger>
      </div>
      <Drawer.Content>
        <div class="flex shrink-0 items-center gap-1 px-4 py-2">
          <Drawer.Title class="mr-auto">{m.tern_tray_title()}</Drawer.Title>
          {@render clear()}
          <Drawer.Close>
            {#snippet child({ props })}
              <Button
                {...props}
                size="icon-touch-sm"
                variant="ghost"
                aria-label={m.tern_tray_collapse()}
                title={m.tern_tray_collapse()}
              >
                <TernIcon name="chev-down" />
              </Button>
            {/snippet}
          </Drawer.Close>
        </div>
        {@render list()}
      </Drawer.Content>
    </Drawer.Root>
  {:else}
    <div
      {@attach shortcuts}
      class="flex max-h-[min(24rem,35dvh)] min-w-0 flex-col"
    >
      <div class="flex shrink-0 items-center">
        {@render summary({
          onclick: (event: MouseEvent) => {
            open = !open;
            if (!open && event.currentTarget instanceof HTMLElement)
              onrestore(event.currentTarget);
          },
        })}
        {#if open}{@render clear()}{/if}
      </div>
      {#if open}{@render list()}{/if}
    </div>
  {/if}
{/if}
