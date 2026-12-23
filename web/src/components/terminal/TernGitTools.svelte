<script lang="ts">
  import type { Snippet } from "svelte";
  import {
    fields,
    label,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import { gesture, type TernView } from "./tern-view";
  import TernActions from "./TernActions.svelte";

  let {
    node,
    view,
    tree,
  }: {
    node: TernNode;
    view: TernView;
    tree: Snippet<[TernNode]>;
  } = $props();

  const close = $derived(
    node.children.find(
      (child) => fields(child.props.actions).click === "close",
    ),
  );
  const overflow = $derived(
    node.children
      .flatMap((child) => {
        if (
          child === close ||
          child.kind === "tabs" ||
          child.props.hidden ||
          child.props.folded
        )
          return [];
        return child.kind === "row" ? child.children : [child];
      })
      .filter(
        (item) =>
          item.kind === "button" && !item.props.hidden && !item.props.folded,
      ),
  );
  const menu = $derived({
    hold: overflow.map(({ id, props }) => ({
      id,
      label: label(props.aria ?? props.title ?? props.text ?? props.label),
      icon:
        fields(props.actions).click === "next-hunk"
          ? "chev-down"
          : label(props.icon),
      disabled: !!props.disabled,
    })),
  });
</script>

<div class="flex min-w-0 items-center gap-1">
  {#each node.children as child (child)}
    {#if child.kind === "tabs"}
      {@render tree(child)}
    {:else if child !== close}
      <div class="hidden @xl:block">{@render tree(child)}</div>
    {/if}
  {/each}
  <div class="ml-auto @xl:hidden">
    <TernActions
      actions={menu}
      {view}
      disabled={!view.writable || !!node.props.disabled}
      onaction={(id) => {
        const item = overflow.find((child) => child.id === id);
        if (item) gesture(view, item);
      }}
    />
  </div>
  {#if close}{@render tree(close)}{/if}
</div>
