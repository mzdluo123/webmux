<script lang="ts">
  import type { Snippet } from "svelte";
  import IconChevronRight from "~icons/tabler/chevron-right";
  import { Button } from "$lib/components/ui/button";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import { ListButton } from "$lib/components/ui/list-button";
  import UserMessage from "../shared/UserMessage.svelte";
  import TernAgent from "./TernAgent.svelte";
  import TernApproval from "./TernApproval.svelte";
  import TernChecklist, {
    taskClosed,
    taskStatus,
  } from "./TernChecklist.svelte";
  import { hasUserTools, workRole, runDetails } from "./omp-work";
  import { m } from "$lib/paraglide/messages.js";
  import {
    entries,
    fields,
    label,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import TernActions from "./TernActions.svelte";
  import TernElapsed from "./TernElapsed.svelte";
  import TernIcon from "./TernIcon.svelte";
  import TernText from "./TernText.svelte";
  import TernTaskDetail from "./TernTaskDetail.svelte";
  import { fold, tone, type TernView } from "./tern-view";

  let {
    node,
    view,
    tree,
    inStep = false,
  }: {
    node: TernNode;
    view: TernView;
    tree: Snippet<[TernNode]>;
    inStep?: boolean;
  } = $props();
  const p = $derived(node.props);
  const kind = $derived(node.kind);
  const role = $derived(workRole(p.role));
  const user = $derived(role === "user" || p.tone === "user");
  const tool = $derived(
    kind === "tool" || kind === "agent" || kind === "checklist",
  );
  const header = $derived(p.head ?? p.title ?? p.name ?? p.label);
  // omp sends a real row (including a live rate and timer) or a text label
  // as the thinking section's first child, rather than a static head prop.
  const thinkingHead = $derived(
    !header && role === "thinking" ? node.children[0] : undefined,
  );
  const stats = $derived(kind === "agent" ? fields(p.stats) : {});
  const intent = $derived(label(p.intent));
  const target = $derived(label(p.target));
  const command = $derived(label(p.command));
  const task = $derived.by(() => {
    if (kind !== "tool" || p.status === "ask") return;
    const run =
      node.children.find(
        (part) =>
          part.props.role === "omp.run" &&
          !part.props.hidden &&
          !part.props.folded,
      ) ?? node;
    if (
      run.children.some(
        (part) =>
          (part.kind === "shell" ||
            part.props.role === "omp.tool.bash.command") &&
          !part.props.hidden &&
          !part.props.folded,
      )
    )
      return run;
  });
  const collapsible = $derived(
    !!p.collapsible || (tool && p.collapsible !== false),
  );
  const hud = $derived(
    kind === "checklist" && (p.mode === "hud" || p.hud === true),
  );
  let hudOpen = $state(false);
  const collapsed = $derived(
    hud ? !hudOpen : !inStep && collapsible && node.collapsed,
  );
  // With preview=children the run stays visible; its own command/output
  // nodes apply their preview limits. Prefer the run's more precise foot.
  let contentHeight = $state(0);
  let previewHeight = $state(0);
  const preview = $derived(fields(p.preview));
  const lines = $derived(preview.tail ?? preview.lines);
  const clamp = $derived(
    collapsed && typeof lines === "number" && lines > 0 ? lines : 0,
  );
  const showChildren = $derived(
    !collapsed || (kind === "tool" && (p.preview === "children" || clamp > 0)),
  );
  const details = $derived(
    kind === "tool" && showChildren ? runDetails(node) : undefined,
  );
  const took = $derived(p.took ?? stats.took);
  const age = $derived(p.age ?? stats.age);
  const showCommand = $derived(
    command && command !== target && !details?.command,
  );
  const status = $derived.by(() => {
    if (details?.state) return "";
    if (typeof p.exit === "number" && p.exit !== 0)
      return m.s4_exit_status_code({ code: String(p.exit) });
    if (p.note && kind === "tool") return label(p.note);
    switch (p.status) {
      case "pending":
        return m.s3_tool_status_pending();
      case "running":
        return m.s1_status_running();
      case "done":
        return m.s3_status_completed();
      case "failed":
      case "error":
        return m.s3_tool_status_failed();
      case "cancelled":
        return m.s3_tool_status_cancelled();
      case "ask":
        return m.s3_waiting_permission();
      default:
        return label(p.status);
    }
  });
  const phases = $derived(entries(p.phases));
  const items = $derived(phases.flatMap((phase) => entries(phase.items)));
  const openItems = $derived(items.filter((item) => !taskClosed(item)));
  const currentTask = $derived(
    openItems.find((item) => taskStatus(item) === "active") ?? openItems[0],
  );
  const disabled = $derived(!view.writable || !!p.disabled);
  const menuActions = $derived.by(() => {
    if (!user || !fields(p.actions).hold) return p.actions;
    const tools = node.children.find(
      (child) => child.props.role === "omp.user.tools",
    );
    if (!tools || tools.props.hidden || tools.props.folded) return p.actions;
    const visible = tools.children.filter(
      (child) => !child.props.hidden && !child.props.folded,
    );
    return {
      hold: entries(fields(p.actions).hold).filter(
        (action) =>
          !visible.some(
            (child) => fields(child.props.actions).click === action.id,
          ),
      ),
    };
  });
</script>

{#snippet heading()}
  {#if collapsible}
    <IconChevronRight
      aria-hidden="true"
      class={collapsed ? "size-4 shrink-0" : "size-4 shrink-0 rotate-90"}
    />
  {/if}
  {#if tool || p.icon}<span class={["shrink-0", tone(p.status)]}
      ><TernIcon
        name={label(p.icon) ||
          (kind === "checklist" ? "list" : p.name === "bash" ? "bash" : "tool")}
      /></span
    >{/if}
  {#if thinkingHead}
    <div class="min-w-0 text-xs text-muted-foreground">
      {@render tree(thinkingHead)}
    </div>
  {:else}
    <span
      class="flex min-w-0 flex-1 flex-wrap items-baseline gap-x-2 gap-y-1 wrap-anywhere"
    >
      <span class="text-sm font-medium"
        ><TernText
          value={header ?? (hud ? currentTask?.text : undefined) ?? kind}
        /></span
      >
      {#if intent && intent !== target && intent !== label(header) && (p.status === "running" || !target)}
        <span class="text-sm text-muted-foreground">{intent}</span>
      {/if}
      {#if target && target !== label(header) && !(details?.command && target === command)}
        <span
          class={[
            "min-w-0 text-muted-foreground",
            p.targetKind === "text" ? "text-sm" : "font-mono text-xs",
          ]}><TernText value={p.target} /></span
        >
      {/if}
      {#if kind === "tool"}
        {#if Array.isArray(p.meta)}
          {#each p.meta as fact, i (i)}
            <span class="text-xs text-muted-foreground"
              ><TernText value={fact} /></span
            >
          {/each}
        {/if}
        {#each entries(p.badges) as badge (badge)}
          <span
            class={["text-xs", tone(badge.tone)]}
            title={label(badge.title) || undefined}>{label(badge.text)}</span
          >
        {/each}
      {/if}
    </span>
  {/if}
  {#if items.length}<span class="font-mono text-xs tabular-nums"
      >{items.length - openItems.length}/{items.length}</span
    >{/if}
  {#if status}<span
      class={["ml-auto max-w-1/3 text-xs wrap-anywhere", tone(p.status)]}
      >{status}</span
    >{/if}
  {#if !thinkingHead && !details?.time && (typeof took === "number" || (p.status === "running" && typeof age === "number"))}
    <span class="shrink-0"
      ><TernElapsed {node} active={view.active} {age} stopped={took} /></span
    >
  {/if}
{/snippet}

{#snippet body()}
  <div
    class={[
      "flex min-w-0 flex-col gap-2",
      (kind === "agent" || kind === "checklist") && "surface-panel p-2",
      kind === "tool" && "gap-y-1",
      role === "welcome" && "mx-auto mt-4 w-full max-w-xl gap-4 py-4 sm:mt-12",
      kind === "section" && !thinkingHead && "mt-2 border-t pt-2",
    ]}
  >
    {#if !inStep}
      {#if thinkingHead && collapsible}
        <div
          class="relative flex min-h-9 items-center gap-1.5 px-2 any-pointer-coarse:min-h-11"
        >
          <ListButton
            variant="compact-row"
            class="absolute inset-0 h-full"
            {disabled}
            aria-label={m.s3_tool_thought()}
            aria-expanded={!collapsed}
            onclick={() => fold(view, node)}
          />
          <div
            class="pointer-events-none relative flex min-w-0 items-center gap-1.5"
          >
            {@render heading()}
          </div>
        </div>
      {:else if task}
        <div class="flex min-w-0 items-center gap-1">
          {#if collapsible}
            <ListButton
              variant="compact-row"
              class="min-w-0 flex-1"
              {disabled}
              aria-expanded={!collapsed}
              onclick={() => fold(view, node)}
            >
              {@render heading()}
            </ListButton>
          {:else}
            <div class="flex min-w-0 flex-1 items-center gap-2">
              {@render heading()}
            </div>
          {/if}
          <TernTaskDetail
            {node}
            run={task}
            title={intent || label(header) || command}
            {view}
            {tree}
          />
        </div>
      {:else if collapsible}
        <ListButton
          variant="compact-row"
          title={intent || undefined}
          {disabled}
          aria-expanded={!collapsed}
          onclick={() => {
            if (!hud) fold(view, node);
            else if (view.send(node, { ev: "activate", item: "hud" }))
              hudOpen = !hudOpen;
          }}
        >
          {@render heading()}
        </ListButton>
      {:else if header || thinkingHead}
        <div
          class="flex min-w-0 items-center gap-2"
          title={intent || undefined}
        >
          {@render heading()}
        </div>
      {/if}
    {/if}
    {#if showCommand}
      <ScrollArea viewportClasses="max-h-24 overscroll-contain">
        <pre
          class="rounded-md bg-muted p-2 font-mono text-xs whitespace-pre-wrap">$ {command}</pre>
      </ScrollArea>
    {/if}
    {#if kind === "agent"}
      <TernAgent agent={p} {stats} />
    {/if}
    {#if !collapsed}
      {#if p.description || p.summary}<div
          class="text-sm text-muted-foreground"
        >
          <TernText value={p.description ?? p.summary} />
        </div>{/if}
      {#if kind === "checklist"}
        <TernChecklist {phases} items={p.items ?? p.tasks} />
      {/if}
    {/if}
    {#if showChildren}
      {#snippet contents()}
        {#each node.children as child (child)}
          {#if child !== thinkingHead && !(user && child.props.role === "omp.user.tools")}{@render tree(
              child,
            )}{/if}
        {/each}
        {#if p.foot}<div class="text-xs text-muted-foreground">
            <TernText value={p.foot} />
          </div>{/if}
      {/snippet}
      {#if clamp}
        <div
          class={[
            "flex min-w-0",
            preview.tail ? "flex-col-reverse" : "flex-col",
          ]}
        >
          <div
            bind:clientHeight={previewHeight}
            class={[
              "flex max-h-(--preview-height) flex-col overflow-hidden",
              preview.tail && "justify-end",
            ]}
            style:--preview-height={`${clamp}lh`}
          >
            <div bind:clientHeight={contentHeight} class="shrink-0">
              {@render contents()}
            </div>
          </div>
          {#if contentHeight > previewHeight}
            <ListButton
              variant="compact-row"
              {disabled}
              onclick={() => fold(view, node)}
              >{m.s5_diff_expand_all()}</ListButton
            >
          {/if}
        </div>
      {:else}
        {@render contents()}
      {/if}
    {/if}
    {#if kind === "tool" && p.status === "ask"}
      <TernApproval {node} {view} />
    {/if}
    {#if !user && (fields(p.actions).hold || p.tools)}
      {@render controls()}
    {/if}
  </div>
{/snippet}

{#snippet controls()}
  <div class="flex flex-wrap items-center justify-end gap-1">
    {#each entries(p.tools) as action (action)}
      <Button
        variant="ghost"
        size="sm"
        disabled={disabled || !!action.disabled}
        onclick={() => view.send(node, { ev: "action", act: action.id })}
      >
        <TernText value={action.label ?? action.id} />
      </Button>
    {/each}
    {#if fields(p.actions).hold}
      <TernActions
        actions={menuActions}
        {view}
        {disabled}
        onaction={(act) => view.send(node, { ev: "action", act })}
      />
    {/if}
  </div>
{/snippet}

{#if user}
  <div class="group/message flex min-w-0 flex-col items-end">
    <UserMessage>{@render body()}</UserMessage>
    {#if hasUserTools(node) || fields(p.actions).hold || p.tools}
      <div
        class="flex max-w-full flex-wrap items-center justify-end text-muted-foreground pointer-fine:opacity-0 pointer-fine:group-hover/message:opacity-100 pointer-fine:focus-within:opacity-100 any-pointer-coarse:opacity-100"
      >
        {#each node.children as child (child)}
          {#if child.props.role === "omp.user.tools"}{@render tree(child)}{/if}
        {/each}
        {@render controls()}
      </div>
    {/if}
  </div>
{:else}
  {@render body()}
{/if}
