<script lang="ts">
  import type { Snippet } from "svelte";
  import type { TernNode } from "../../hooks/terminal/tern-document.svelte";
  import type { TernView } from "./tern-view";
  import type { TrayRow, TrayTask } from "./tern-tray";
  import TernTray from "./TernTray.svelte";

  let {
    tasks,
    view,
    tree,
    peek,
  }: {
    tasks: Map<string, TrayTask>;
    view: TernView;
    tree: Snippet<[TernNode]>;
    peek?: TernNode;
  } = $props();

  let open = $state(false);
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

  export function history() {
    return rows.length && !open && !active && !failed && !settled
      ? show
      : undefined;
  }
  function show() {
    open = true;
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
    if (!rows.length) open = false;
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

{#if rows.length && view.active}
  <TernTray
    {rows}
    bind:open={() => open, toggle}
    show={active || failed || settled}
    writable={view.writable}
    onaction={action}
    onclear={clear}
    onrestore={(trigger) => view.restoreFocus(undefined, trigger)}
    {tree}
    {peek}
  />
{/if}
