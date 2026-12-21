<script lang="ts">
  import { Button } from "$lib/components/ui/button";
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
  import TernContent from "./TernContent.svelte";
  import TernEditor from "./TernEditor.svelte";
  import TernIcon from "./TernIcon.svelte";
  import TernPanel from "./TernPanel.svelte";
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
  const title = $derived(label(p.title ?? p.aria) || undefined);
  const name = $derived(
    label(p.aria ?? p.text ?? p.label ?? p.title ?? p.name ?? actions.click) ||
      k,
  );
  const horizontal = $derived(k === "row" || k === "status");
  const working = $derived(role === "omp.working");
  const stop = $derived(
    role === "omp.working.stop" || role === "omp.composer.stop",
  );

  function hasStop(item: TernNode): boolean {
    const props = item.props;
    if (props.hidden || props.folded || props.disabled) return false;
    return (
      (props.role === "omp.working.stop" &&
        fields(props.actions).click === "interrupt") ||
      item.children.some(hasStop)
    );
  }

  // omp can expose the same interrupt in both the working row and composer.
  // Keep the composer fallback when the working row is absent or folded.
  const duplicateStop = $derived.by(() => {
    if (role !== "omp.composer.stop" || actions.click !== "interrupt")
      return false;
    let root = node;
    while (root.id !== "dock" && root.parent) root = root.parent;
    return root.id === "dock" && hasStop(root);
  });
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
    "flex min-w-0",
    gap,
    working
      ? "flex-row items-center py-1"
      : horizontal
        ? "flex-row flex-wrap"
        : "flex-col",
    p.align === "center" || k === "status"
      ? "items-center"
      : p.align === "baseline"
        ? "items-baseline"
        : p.align === "start" && horizontal
          ? "items-start"
          : "",
    p.justify === "end" || role === "omp.actions"
      ? "justify-end"
      : p.justify === "between"
        ? "justify-between"
        : p.justify === "center"
          ? "justify-center"
          : "",
    k === "status" && "text-xs text-muted-foreground",
    role === "omp.editor" && "rounded-lg border bg-card p-3",
    role === "omp.approval" &&
      "rounded-lg border border-warning/50 bg-card p-3",
    role === "omp.approval.term" && "rounded-md bg-muted p-3",
    role === "omp.approval.bar" && "font-semibold",
    role === "omp.composer.bar" && "text-xs text-muted-foreground",
    role === "omp.user.tools" &&
      "min-h-9 justify-end pr-10 text-xs text-muted-foreground",
    role === "omp.welcome.tip" && "border-t pt-3 text-sm",
    role === "omp.ask.card" && "rounded-lg border bg-card p-4",
    (working || role === "omp.run.foot") && "text-xs text-muted-foreground",
    role === "omp.run.foot" && "mt-1 tabular-nums",
    role === "omp.run" && "gap-y-1",
  ]);

  function click(event: MouseEvent) {
    if (event.detail < 2) gesture(view, node);
  }
</script>

{#snippet descendants()}
  {#each node.children as child (child)}
    {@render tree(child)}
  {/each}
{/snippet}

{#if !p.hidden && !p.folded && !duplicateStop}
  <div
    data-tern-id={node.id}
    data-tern-kind={k}
    data-tern-role={typeof role === "string" ? role : undefined}
    class={[
      "min-w-0 max-w-full",
      (!!p.grow || k === "editor" || k === "input") && "flex-1",
      node.parent?.props.role === "omp.working" &&
        role !== "omp.working.label" &&
        !p.grow &&
        "shrink-0",
      node.parent?.props.role === "omp.working" &&
        k === "spinner" &&
        "flex items-center text-success",
      role === "omp.hud.status" && "flex-1",
      role === "omp.working.label" && "text-sm font-medium",
      role === "omp.usage" && "text-xs text-muted-foreground tabular-nums",
      (role === "omp.composer.send" ||
        role === "omp.composer.stop" ||
        p.side === "right") &&
        "ml-auto",
      role === "omp.ask.legend" && "text-base font-semibold",
      role === "omp.autocomplete" && "order-first",
      k === "overlay" ||
      k === "toast" ||
      k === "picker" ||
      k === "prefs" ||
      node.parent?.id === "layer"
        ? "pointer-events-auto"
        : "",
    ]}
  >
    {#if stop && clickable}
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
              <span class={child.kind === "kbd" ? "max-sm:hidden" : undefined}>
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
            variant="row"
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
                !fields(child.props.actions).click &&
                  child.kind !== "button" &&
                  "pointer-events-none",
              ]}
            >
              {@render tree(child)}
            </div>
          {/each}
        </div>
      {:else if k === "row" && role === "omp.turn.usage"}
        <TernUsage {node} {tree} />
      {:else if node.id === "main" || role === "omp.compact"}
        <div class={flow}><TernSteps {node} {tree} /></div>
      {:else}
        <div class={flow} {title}>{@render descendants()}</div>
      {/if}
    {:else if k === "card" || k === "section" || k === "tool" || k === "agent" || k === "checklist"}
      <TernWork {node} {view} {tree} />
    {:else if k === "picker" || k === "prefs"}
      <TernPanel {node} {view}>{@render descendants()}</TernPanel>
    {:else if k === "overlay" || k === "toast"}
      <div
        class="flex max-h-80 min-w-0 flex-col gap-2 overflow-auto overscroll-contain rounded-lg border bg-popover p-2 text-popover-foreground shadow-lg"
      >
        {#if p.title}<div class="font-semibold">{title}</div>{/if}
        {#if p.text || p.spans}<TernText value={p.text ?? p.spans} />{/if}
        {@render descendants()}
      </div>
    {:else if k === "list"}
      <div
        class="flex max-h-72 flex-col gap-1 overflow-auto overscroll-contain"
      >
        {#if node.children.length}{@render descendants()}{:else}<TernText
            value={p.empty}
          />{/if}
      </div>
    {:else if k === "item"}
      {@const selected =
        node.parent?.props.selected === node.id || !!p.selected}
      <ListButton
        variant={role === "omp.approval.choice" ? "option" : "compact-row"}
        class={role === "omp.approval.choice"
          ? "flex min-h-11 w-full items-center sm:min-h-9"
          : undefined}
        aria-pressed={role === "omp.approval.choice" ? selected : undefined}
        {disabled}
        {title}
        aria-current={selected ? "true" : undefined}
        onclick={click}
        ondblclick={() => gesture(view, node, true)}
      >
        {#if p.icon}<TernIcon
            name={label(p.icon)}
          />{:else if role === "omp.approval.choice"}<IconShield
            class="mr-1.5 size-4 shrink-0 text-muted-foreground"
            aria-hidden="true"
          />{/if}
        <span
          class="flex min-w-0 grow flex-wrap items-baseline gap-x-2 text-sm wrap-anywhere"
        >
          <TernText value={p.label ?? p.text} />
          {#if p.detail}<span class="text-xs text-muted-foreground"
              ><TernText value={p.detail} /></span
            >{/if}
        </span>
        {#if selected}<TernIcon name="check" />{/if}
      </ListButton>
      {@render descendants()}
    {:else if k === "tabs"}
      <div class="flex max-w-full gap-1 overflow-x-auto border-b">
        {#each entries(p.items) as tab (tab)}
          <ListButton
            variant="tab"
            disabled={disabled || !!tab.disabled}
            aria-current={tab.id === p.selected ? "true" : undefined}
            onclick={() => {
              view.send(node, { ev: "select", item: tab.id });
              view.focusTerminal();
            }}
            ><span
              class={[
                "block border-b-2 py-1 whitespace-nowrap",
                tab.id === p.selected
                  ? "border-primary font-semibold"
                  : "border-transparent hover:border-border",
              ]}><TernText value={tab.label ?? tab.id} /></span
            ></ListButton
          >
        {/each}
      </div>
      {@render descendants()}
    {:else if k === "input" || k === "editor"}
      <TernEditor {node} {view} />
    {:else if k === "button"}
      <Button
        {disabled}
        {title}
        aria-label={name}
        variant={p.variant === "primary" ? "default" : "outline"}
        onclick={click}
        ondblclick={() => gesture(view, node, true)}
      >
        {#if p.icon}<TernIcon name={label(p.icon)} />{/if}
        <TernText value={p.text ?? p.label} />
      </Button>
    {:else if clickable}
      {#if k === "icon"}
        <Button
          variant="ghost"
          size="icon-sm"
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
