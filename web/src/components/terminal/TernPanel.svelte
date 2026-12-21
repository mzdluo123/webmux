<script lang="ts">
  import type { Snippet } from "svelte";
  import IconX from "~icons/tabler/x";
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
    record,
    type Props,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import type { TernView } from "./tern-view";
  import TernEditor from "./TernEditor.svelte";
  import TernIcon from "./TernIcon.svelte";
  import TernPreferences from "./TernPreferences.svelte";
  import TernText from "./TernText.svelte";

  let {
    node,
    view,
    children,
  }: { node: TernNode; view: TernView; children: Snippet } = $props();
  const p = $derived(node.props);
  const picker = $derived(node.kind === "picker");
  const disabled = $derived(!view.writable || !!p.disabled);
  const title = $derived(label(p.title) || node.kind);
  const bar = $derived(
    entries(p.actions).filter(
      (action) => action.id !== "close" && !action.hidden,
    ),
  );
  const items = $derived.by(() => {
    const source = entries(p.items);
    if (!Array.isArray(p.order)) return source;
    const lookup = new Map(source.map((item) => [item.id, item]));
    const result: Props[] = [];
    for (const key of p.order) {
      const item = record(key) ? key : lookup.get(key);
      if (item) result.push(item);
    }
    return result;
  });
  let list = $state<HTMLDivElement>();
  $effect(() => {
    if (!list || !p.selected || !view.active) return;
    list
      .querySelector('[aria-current="true"]')
      ?.scrollIntoView({ block: "nearest" });
  });

  function act(id: unknown, value?: string) {
    view.send(node, { ev: "action", act: id, ...(value ? { value } : {}) });
    view.focusTerminal();
  }
</script>

{#snippet options(action: string, data: unknown, selected: unknown)}
  {#if Array.isArray(data) && data.length}
    <NativeSelect
      class="min-w-0 max-w-full flex-1"
      {disabled}
      aria-label={`${title} · ${action}`}
      value={label(selected)}
      onchange={(event) => act(action, event.currentTarget.value)}
    >
      {#each entries(data) as entry (entry)}
        {#if !entry.hidden}
          <NativeSelectOption
            disabled={!!entry.disabled}
            value={label(entry.id)}
            >{label(entry.label ?? entry.id)}{typeof entry.count === "number"
              ? ` (${entry.count})`
              : ""}</NativeSelectOption
          >
        {/if}
      {/each}
    </NativeSelect>
  {/if}
{/snippet}

{#snippet actions(data: Props[])}
  {#each data as action (action)}
    <Button
      size="sm"
      variant={action.primary ? "default" : "outline"}
      disabled={disabled || !!action.disabled}
      onclick={() => act(action.id)}
    >
      {#if action.icon}<TernIcon name={label(action.icon)} />{/if}
      <TernText value={action.label ?? action.id} />
    </Button>
  {/each}
{/snippet}

<div
  class="pointer-events-auto flex min-h-0 flex-col gap-3 rounded-lg border bg-card p-3 text-card-foreground shadow-lg sm:p-4"
>
  <div class="flex flex-wrap items-center gap-2">
    {#if p.icon}<TernIcon name={label(p.icon)} />{/if}
    <h2 class="min-w-0 flex-1 text-base font-semibold">{title}</h2>
    {@render actions(entries(p.headActions))}
    <Button
      variant="ghost"
      size="icon-sm"
      {disabled}
      aria-label={m.s1_close()}
      title={m.s1_close()}
      onclick={() => act("close")}><IconX aria-hidden="true" /></Button
    >
  </div>
  {#if p.lead}<p class="text-muted-foreground">
      <TernText value={p.lead} />
    </p>{/if}
  {#if picker}<TernEditor {node} {view} />{/if}
  <div class="flex min-w-0 flex-wrap gap-2">
    {@render options("page", p.pages, p.page)}
    {@render options("scope", p.scopes, p.scope)}
    {@render options("tab", p.tabs, p.tab)}
    {@render options("strip", p.strip, p.selected)}
    {@render options("level", fields(p.level).steps, fields(p.level).value)}
  </div>
  {#if picker}
    <div class="flex min-h-0 min-w-0 flex-col gap-3 sm:flex-row">
      <div
        bind:this={list}
        class="max-h-80 min-h-0 min-w-0 flex-1 overflow-auto overscroll-contain"
      >
        {#each items as item, index (index)}
          {#if item.group && !item.id}
            <div class="px-2 py-1 text-xs font-semibold text-muted-foreground">
              <TernText value={item.label ?? item.group} />
            </div>
          {:else if !item.hidden}
            <ListButton
              variant="compact-row"
              disabled={disabled || !!item.disabled}
              aria-current={item.id === p.selected ? "true" : undefined}
              onclick={(event) => {
                if (event.detail > 1) return;
                view.send(node, { ev: "select", item: item.id });
                view.focusTerminal();
              }}
              ondblclick={() =>
                view.send(node, { ev: "activate", item: item.id })}
            >
              {#if item.icon || fields(item.mark).icon}<TernIcon
                  name={label(item.icon ?? fields(item.mark).icon)}
                />{/if}
              <span class="flex min-w-0 grow flex-col gap-1">
                <span
                  class={["text-sm wrap-anywhere", !!item.mono && "font-mono"]}
                  ><TernText value={item.label ?? item.id} /></span
                >
                {#if item.detail}<span class="text-xs text-muted-foreground"
                    ><TernText value={item.detail} /></span
                  >{/if}
                {#if item.facts}
                  <span
                    class="flex flex-wrap gap-x-2 text-xs text-muted-foreground"
                  >
                    {#each entries(p.columns) as column (column)}
                      {@const fact = fields(item.facts)[label(column.id)]}
                      {#if fact != null}<span
                          >{label(column.head)} {label(fact)}</span
                        >{/if}
                    {/each}
                  </span>
                {/if}
              </span>
              {#each entries(item.badges) as badge (badge)}
                <span
                  class="max-w-1/3 shrink-0 truncate text-xs text-muted-foreground"
                  >{label(badge.text)}</span
                >
              {/each}
            </ListButton>
          {/if}
        {:else}
          <div class="p-3 text-muted-foreground">
            <TernText value={p.empty} />
          </div>
        {/each}
      </div>
      {#if node.children.length}
        <div
          class="flex max-h-80 min-w-0 flex-col gap-2 overflow-auto overscroll-contain border-t pt-3 sm:w-2/5 sm:border-t-0 sm:border-l sm:pt-0 sm:pl-3"
        >
          {@render children()}
        </div>
      {/if}
    </div>
    <div class="flex flex-wrap items-center justify-end gap-2 border-t pt-3">
      {#if record(p.confirm)}
        {@const confirm = p.confirm}
        <span class="mr-auto"
          ><TernText value={confirm.text ?? confirm.title} /></span
        >
        <Button {disabled} variant="outline" onclick={() => act("cancel")}
          >{m.s1_cancel()}</Button
        >
        <Button {disabled} onclick={() => act(confirm.act ?? "confirm")}
          >{label(confirm.label) || m.s1_confirm()}</Button
        >
      {:else}
        {@render actions(bar)}
      {/if}
    </div>
  {:else}
    {@render children()}
    <div
      class="flex max-h-96 min-h-0 flex-col gap-4 overflow-auto overscroll-contain"
    >
      <TernPreferences {node} {view} />
    </div>
  {/if}
</div>
