<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import type { TreeNode } from "../../domains/workspace/workbench-tree";
  import { underRowAction } from "../../hooks/shared/sidebar-row";

  let {
    node,
    actioned,
    reserve,
  }: { node: TreeNode; actioned: boolean; reserve: boolean } = $props();
</script>

{#if node.waiting}<span
    class={[
      "inline-flex w-12 shrink-0 items-center justify-end gap-1 truncate text-right text-xs text-warning",
      actioned && underRowAction,
    ]}
    title={m.s1_waiting_sessions_title({ count: node.waiting })}
    >{#if node.unread}<span
        class="size-1.5 shrink-0 rounded-full bg-info"
        aria-hidden="true"
      ></span>{/if}{m.s1_waiting_count({ count: node.waiting })}</span
  >{:else if node.count}<span
    class={[
      "inline-flex w-12 shrink-0 items-center justify-end gap-1 text-right text-xs tabular-nums",
      node.unread ? "font-medium text-info" : "text-muted-foreground",
      actioned && underRowAction,
    ]}
    title={node.unread
      ? m.session_unread_count_title({ count: node.unread })
      : undefined}
    >{#if node.unread}<span
        class="size-1.5 shrink-0 rounded-full bg-info"
        aria-hidden="true"
      ></span>{/if}{node.count}</span
  >{:else if reserve}<span
    class="w-12 shrink-0 any-pointer-coarse:hidden"
    aria-hidden="true"
  ></span>{/if}
