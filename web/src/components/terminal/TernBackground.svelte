<script lang="ts">
  import type { Snippet } from "svelte";
  import type { TernNode } from "../../hooks/terminal/tern-document.svelte";
  import type { TernView } from "./tern-view";
  import type { projectTray, TrayRow, TrayTask } from "./tern-tray";
  import TernTray from "./TernTray.svelte";

  let {
    tray,
    width,
    view,
    tree,
  }: {
    tray: ReturnType<typeof projectTray>;
    width: number;
    view: TernView;
    tree: Snippet<[TernNode]>;
  } = $props();

  let open = $state(false);
  let minimized = $state(false);
  const tasks = $derived(tray.tasks);
  // A receipt can leave the retained transcript while this pane stays open.
  // Keep its local flags only as long as the corresponding surface node.
  let seen = $state.raw(new WeakMap<TernNode, TrayRow["status"]>());
  let cleared = $state.raw(new WeakSet<TernNode>());
  const priority = { failed: 0, running: 1, queued: 2, done: 3, stopped: 4 };
  const rows = $derived.by(() => {
    const items: TrayTask[] = [];
    for (const row of tasks.values()) {
      if (
        (row.status === "done" || row.status === "stopped") &&
        cleared.has(row.source)
      )
        continue;
      items.push(row);
    }
    return items.sort((a, b) => priority[a.status] - priority[b.status]);
  });
  const active = $derived(
    rows.some((row) => row.status === "running" || row.status === "queued"),
  );
  const failed = $derived(
    rows.some(
      (row) => row.status === "failed" && seen.get(row.source) !== row.status,
    ),
  );
  const settled = $derived(
    rows.some(
      (row) =>
        (row.status === "done" || row.status === "stopped") &&
        seen.get(row.source) !== row.status,
    ),
  );

  // A quiet tray leaves the composer once the user has had time to see it.
  // Never take an open list away, even when its last task finishes.
  $effect(() => {
    if (!view.active || open || active || failed || !settled) return;
    const timer = window.setTimeout(() => toggle(false), 3000);
    return () => window.clearTimeout(timer);
  });

  const visible = $derived(!!tray.checklist || active || failed || settled);
  export function pinned() {
    return view.active && width >= 1200 && !minimized && (visible || open);
  }
  export function history() {
    return rows.length && !open && !visible ? show : undefined;
  }
  function show() {
    minimized = false;
    open = true;
  }
  function collapse() {
    minimized = true;
    toggle(false);
  }
  function toggle(next: boolean) {
    if (!next) {
      const viewed = new WeakMap<TernNode, TrayRow["status"]>();
      for (const row of rows) {
        if (row.status !== "running" && row.status !== "queued")
          viewed.set(row.source, row.status);
      }
      seen = viewed;
    }
    open = next;
  }
  function clear() {
    const finished = new WeakSet<TernNode>();
    for (const row of tasks.values()) {
      if (row.status === "done" || row.status === "stopped")
        finished.add(row.source);
    }
    cleared = finished;
    if (!rows.length && !tray.checklist) open = false;
  }
  function action(row: TrayRow, kind: "open" | "stop" | "retry") {
    const target = tasks.get(row.key)?.[kind];
    if (!target || !view.writable) return;
    const { node, ...event } = target;
    if (!view.send(node, { ev: "action", ...event })) return;
    if (kind !== "stop" && target.act !== "tray.peek") {
      toggle(false);
      view.restoreFocus();
    }
  }
</script>

{#if (visible || open) && view.active}
  <TernTray
    {rows}
    {tray}
    {width}
    {view}
    {tree}
    inline={pinned()}
    bind:open={() => open, toggle}
    onexpand={() => (minimized = false)}
    oncollapse={collapse}
    onaction={action}
    onclear={clear}
  />
{/if}
