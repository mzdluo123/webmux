<script lang="ts">
  import type { Snippet } from "svelte";
  import IconChevronRight from "~icons/tabler/chevron-right";
  import { Button } from "$lib/components/ui/button";
  import { ListButton } from "$lib/components/ui/list-button";
  import {
    NativeSelect,
    NativeSelectOption,
  } from "$lib/components/ui/native-select";
  import { m } from "$lib/paraglide/messages.js";
  import {
    entries,
    fields,
    label,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import TernActions from "./TernActions.svelte";
  import TernIcon from "./TernIcon.svelte";
  import TernText from "./TernText.svelte";
  import { fold, tone, type TernView } from "./tern-view";

  let {
    node,
    view,
    children,
  }: { node: TernNode; view: TernView; children: Snippet } = $props();
  const p = $derived(node.props);
  const kind = $derived(node.kind);
  const user = $derived(p.role === "omp.user" || p.tone === "user");
  const tool = $derived(
    kind === "tool" || kind === "agent" || kind === "checklist",
  );
  const header = $derived(p.head ?? p.title ?? p.name ?? p.label);
  const collapsible = $derived(
    !!p.collapsible || (tool && p.collapsible !== false),
  );
  const hud = $derived(
    kind === "checklist" && (p.mode === "hud" || p.hud === true),
  );
  let hudOpen = $state(false);
  const collapsed = $derived(hud ? !hudOpen : collapsible && node.collapsed);
  const phases = $derived(entries(p.phases));
  const items = $derived(phases.flatMap((phase) => entries(phase.items)));
  const openItems = $derived(
    items.filter((item) => item.status !== "done" && item.status !== "dropped"),
  );
  const currentTask = $derived(
    openItems.find((item) => item.status === "active") ?? openItems[0],
  );
  const ask = $derived(fields(p.ask));
  const disabled = $derived(!view.writable || !!p.disabled);
  const scopes = $derived(
    Array.isArray(ask.scopes)
      ? entries(ask.scopes)
      : [
          { id: "once", label: m.s3_tern_once() },
          { id: "session", label: m.s3_tern_session() },
          { id: "always", label: m.s3_tern_always() },
        ],
  );
  let scope = $derived(
    label(ask.scope) || (p.confirm === "scopes" ? label(scopes[0]?.id) : ""),
  );

  function decide(act: string) {
    view.send(node, { ev: "action", act, ...(scope ? { value: scope } : {}) });
    view.focusTerminal();
  }
</script>

{#snippet heading()}
  {#if collapsible}
    <IconChevronRight
      aria-hidden="true"
      class={collapsed ? "size-4 shrink-0" : "size-4 shrink-0 rotate-90"}
    />
  {/if}
  {#if tool || p.icon}<TernIcon
      name={label(p.icon) || `tool.${label(p.name) || kind}`}
    />{/if}
  <span class="min-w-0 text-sm font-medium wrap-anywhere"
    ><TernText
      value={header ?? (hud ? currentTask?.text : undefined) ?? kind}
    /></span
  >
  {#if items.length}<span class="font-mono text-xs tabular-nums"
      >{items.length - openItems.length}/{items.length}</span
    >{/if}
  {#if p.status}<span class={["ml-auto text-xs", tone(p.status)]}
      >{label(p.status)}</span
    >{/if}
  {#if typeof p.took === "number"}<span
      class="font-mono text-xs text-muted-foreground"
      >{p.took < 1000 ? `${p.took}ms` : `${(p.took / 1000).toFixed(1)}s`}</span
    >{/if}
{/snippet}

{#snippet tasks(value: unknown)}
  {#each entries(value) as item (item)}
    <div class="flex items-start gap-2 text-sm">
      <span class={tone(item.status ?? item.state)}
        ><TernIcon
          name={item.done || item.status === "done" ? "check" : "circle"}
        /></span
      >
      <span class="min-w-0 grow">
        <span
          class={[
            item.status === "active" && "font-medium",
            (item.status === "done" || item.status === "dropped") &&
              "text-muted-foreground line-through",
          ]}
          ><TernText
            value={item.text ?? item.label ?? item.title ?? item.content}
          /></span
        >
        {#if item.note}<span
            class={[
              "block text-xs",
              item.status === "blocked"
                ? "text-warning"
                : "text-muted-foreground",
            ]}><TernText value={item.note} /></span
          >{/if}
      </span>
      <span class="text-xs text-muted-foreground"
        >{label(item.status ?? item.state)}</span
      >
    </div>
  {/each}
{/snippet}

<div
  class={[
    "flex min-w-0 flex-col gap-2",
    user &&
      "relative ml-auto w-fit max-w-full rounded-lg bg-muted px-4 py-3 sm:max-w-5/6",
    tool && "rounded-lg border p-2",
    p.role === "omp.welcome" &&
      "mx-auto mt-4 w-full max-w-xl gap-4 py-4 sm:mt-12",
    kind === "section" && "mt-2 border-t pt-2",
  ]}
>
  {#if collapsible}
    <ListButton
      variant="compact-row"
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
  {:else if header}
    <div class="flex items-center gap-2">{@render heading()}</div>
  {/if}
  {#if p.command && (collapsed || !node.children.some((child) => child.kind === "shell" || child.props.role === "omp.run"))}
    <pre
      class="overflow-auto rounded-md bg-muted p-2 font-mono text-xs whitespace-pre-wrap">$ {label(
        p.command,
      )}</pre>
  {/if}
  {#if kind === "agent"}
    {@const stats = fields(p.stats)}
    <div
      class="flex flex-wrap items-center gap-2 text-xs text-muted-foreground"
    >
      {#if p.task}<div class="w-full text-sm text-foreground">
          <TernText value={p.task} />
        </div>{/if}
      {#if p.model}<span class="font-mono">{label(p.model)}</span>{/if}
      {#each entries(p.badges) as badge (badge)}
        <span class={tone(badge.tone)}>{label(badge.text)}</span>
      {/each}
      {#if stats.tools != null}<span class="inline-flex items-center gap-1"
          ><TernIcon name="tool" />{label(stats.tools)}</span
        >{/if}
      {#if stats.tokens != null}<span class="inline-flex items-center gap-1"
          ><TernIcon name="context" />{label(stats.tokens)}</span
        >{/if}
      {#if stats.cost != null}<span>{label(stats.cost)}</span>{/if}
      {#if typeof stats.took === "number"}<span>{stats.took}ms</span>{/if}
      {#if p.tool}<span
          ><TernText
            value={fields(p.tool).intent ?? fields(p.tool).name}
          /></span
        >{/if}
    </div>
  {/if}
  {#if !collapsed}
    {#if p.description || p.summary}<div class="text-sm text-muted-foreground">
        <TernText value={p.description ?? p.summary} />
      </div>{/if}
    {#if kind === "checklist"}
      {#each phases as phase (phase)}
        {@const rows = entries(phase.items)}
        {@const done = rows.filter(
          (row) => row.status === "done" || row.status === "dropped",
        ).length}
        <details
          open={phase.collapsed === undefined
            ? done !== rows.length
            : !phase.collapsed}
        >
          <summary class="cursor-pointer font-semibold hover:text-primary"
            ><TernText value={phase.title} />
            <span class="font-mono text-xs text-muted-foreground"
              >{done}/{rows.length}</span
            ></summary
          >
          {@render tasks(rows)}
        </details>
      {/each}
      {@render tasks(p.items ?? p.tasks)}
    {/if}
    {@render children()}
    {#if p.foot}<div class="text-xs text-muted-foreground">
        <TernText value={p.foot} />
      </div>{/if}
  {/if}
  {#if kind === "tool" && p.status === "ask"}
    <div class="flex flex-col gap-2 border-t pt-2">
      {#if ask.text}<span class="font-medium text-warning"
          ><TernText value={ask.text} /></span
        >{/if}
      {#if p.confirm === "scopes"}
        <NativeSelect
          {disabled}
          aria-label={label(ask.text) || m.s3_tern_allow()}
          bind:value={scope}
        >
          {#each scopes as option (option)}
            <NativeSelectOption value={label(option.id)}
              >{label(option.label ?? option.id)}</NativeSelectOption
            >
          {/each}
        </NativeSelect>
      {/if}
      <div class="flex flex-wrap justify-end gap-2">
        <Button {disabled} variant="outline" onclick={() => decide("deny")}
          >{label(ask.deny) || m.s3_tern_deny()}</Button
        >
        {#if ask.always !== false && (!p.confirm || p.confirm === "card")}
          <Button {disabled} variant="outline" onclick={() => decide("always")}
            >{label(ask.always) || m.s3_tern_always()}</Button
          >
        {/if}
        <Button {disabled} onclick={() => decide("allow")}
          >{label(ask.allow) || m.s3_tern_allow()}</Button
        >
      </div>
    </div>
  {/if}
  {#if fields(p.actions).hold || p.tools}
    <div
      class={[
        "flex flex-wrap items-center justify-end gap-1",
        user &&
          node.children.some(
            (child) => child.props.role === "omp.user.tools",
          ) &&
          "absolute top-2 right-2",
      ]}
    >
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
          actions={p.actions}
          {disabled}
          onaction={(act) => view.send(node, { ev: "action", act })}
        />
      {/if}
    </div>
  {/if}
</div>
