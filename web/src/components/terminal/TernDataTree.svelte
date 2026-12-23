<script lang="ts">
  import { SvelteMap } from "svelte/reactivity";
  import IconChevronRight from "~icons/tabler/chevron-right";
  import { ListButton } from "$lib/components/ui/list-button";
  import { m } from "$lib/paraglide/messages.js";
  import {
    entries,
    label,
    type Props,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import type { TernView } from "./tern-view";
  import TernDataRows from "./TernDataRows.svelte";
  import TernText from "./TernText.svelte";
  import TernIcon from "./TernIcon.svelte";

  let { node, view }: { node: TernNode; view: TernView } = $props();
  class Branch {
    open: boolean;
    readonly initial: boolean;
    constructor(initial: boolean) {
      this.initial = initial;
      this.open = $state(initial);
    }
  }
  type Item = {
    id: string;
    data: Props;
    level: number;
    branch: { open: boolean };
    end: number;
  };
  // Reconcile even folded descendants so a removed id loses its overrides.
  let previous = new SvelteMap<string, Branch>();
  const items = $derived.by(() => {
    const next = new SvelteMap<string, Branch>();
    const all: Item[] = [];
    const stack = entries(node.props.nodes)
      .reverse()
      .map((data) => ({ data, level: 1 }));
    const ancestors: Item[] = [];
    while (stack.length) {
      const pending = stack.pop();
      if (!pending) break;
      const { data, level } = pending;
      const id = data.id;
      if (typeof id !== "string" || !id || next.has(id)) continue;
      while (ancestors.length >= level) {
        const last = ancestors.pop();
        if (last) last.end = all.length;
      }
      const before = previous.get(id);
      const initial = data.open === true;
      const branch = before?.initial === initial ? before : new Branch(initial);
      next.set(id, branch);
      const item = { id, data, level, branch, end: 0 };
      ancestors.push(item);
      all.push(item);
      for (const child of entries(data.children).reverse())
        stack.push({ data: child, level: level + 1 });
    }
    for (const item of ancestors) item.end = all.length;
    previous = next;
    return all;
  });
  const rows = $derived.by(() => {
    const result = [];
    for (let i = 0; i < items.length;) {
      const item = items[i];
      if (!item) break;
      const parent = item.end > i + 1;
      result.push({ ...item, parent });
      i = parent && !item.branch.open ? item.end : i + 1;
    }
    return result;
  });
</script>

<TernDataRows {rows}>
  {#snippet children(item)}
    {@const name = label(item.data.label)}
    {@const toggle = item.branch.open
      ? m.s1_collapse_node({ label: name })
      : m.s1_expand_node({ label: name })}
    <div
      role="treeitem"
      aria-selected="false"
      aria-label={name}
      aria-level={item.level}
      aria-expanded={item.parent ? item.branch.open : undefined}
      data-key={item.id}
      style:--indent={`${(item.level - 1) * 14}px`}
      class="flex h-7 min-w-0 items-center gap-1 rounded-sm pl-(--indent) hover:bg-hover"
    >
      <span
        class={[
          "flex size-6 shrink-0 items-center justify-center",
          item.level > 1 && "border-l",
        ]}
      >
        {#if item.parent}
          <ListButton
            variant="row"
            class="flex size-6 items-center justify-center"
            title={toggle}
            aria-label={toggle}
            aria-expanded={item.branch.open}
            onclick={(event) => {
              event.stopPropagation();
              item.branch.open = !item.branch.open;
              if (view.writable)
                view.send(node, {
                  ev: "toggle",
                  key: item.id,
                  collapsed: !item.branch.open,
                });
            }}
          >
            <IconChevronRight
              class={[
                "size-3 shrink-0 motion-safe:transition-transform",
                item.branch.open && "rotate-90",
              ]}
              aria-hidden="true"
            />
          </ListButton>
        {/if}
      </span>
      {#if item.data.icon}<span class="size-4 shrink-0 text-muted-foreground"
          ><TernIcon name={label(item.data.icon)} /></span
        >{/if}
      <span class="truncate" title={name}
        ><TernText value={item.data.label} /></span
      >
    </div>
  {/snippet}
</TernDataRows>
