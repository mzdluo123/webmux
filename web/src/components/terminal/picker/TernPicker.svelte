<script lang="ts">
  import type { Snippet } from "svelte";
  import IconBrain from "~icons/tabler/brain";
  import { Button } from "$lib/components/ui/button";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import {
    SegmentedControl,
    SegmentedControlItem,
  } from "$lib/components/ui/segmented-control";
  import { m } from "$lib/paraglide/messages.js";
  import {
    pickerIndex,
    pickerRows,
    pickerWindow,
  } from "../../../domains/terminal/tern-picker";
  import {
    entries,
    fields,
    label,
    record,
    type Props,
    type TernNode,
  } from "../../../hooks/terminal/tern-document.svelte";
  import type { TernView } from "../tern-view";
  import TernEditor from "../TernEditor.svelte";
  import TernText from "../TernText.svelte";
  import PickerActions from "./PickerActions.svelte";
  import PickerChoices from "./PickerChoices.svelte";
  import PickerHeader from "./PickerHeader.svelte";
  import PickerList from "./PickerList.svelte";

  let {
    node,
    view,
    children,
    act,
  }: {
    node: TernNode;
    view: TernView;
    children: Snippet;
    act: (id: unknown, value?: string) => void;
  } = $props();
  const p = $derived(node.props);
  const disabled = $derived(!view.writable || !!p.disabled);
  const title = $derived(
    label(p.title) ||
      (p.noun === "models"
        ? m.s3_tern_picker_models()
        : p.noun === "roles"
          ? m.s3_tern_picker_roles()
          : label(p.noun) || m.s1_kbd_select()),
  );
  const items = $derived(p.items);
  const order = $derived(p.order);
  const index = $derived(pickerIndex(entries(items)));
  const slice = $derived(pickerWindow(p));
  const catalogue = $derived(pickerRows(index, order, slice));
  const selected = $derived(label(p.selected));
  const row = $derived(
    catalogue.visible.has(selected) ? index.get(selected) : undefined,
  );
  const actions = $derived(entries(p.actions));
  const bar = $derived(
    actions.filter((item) => !item.hidden && !item.head && item.id !== "close"),
  );
  const confirm = $derived(
    record(p.confirm) && !p.confirm.hidden ? p.confirm : undefined,
  );
  const strip = $derived(fields(p.strip));
  const level = $derived(fields(p.level));
  const rail = $derived(p.scopeStyle === "rail");
  const agents = $derived(p.noun === "agents");
  const scopes = $derived.by(() => {
    const options = entries(p.scopes);
    if (
      rail &&
      !options.some((item) => item.id === "all") &&
      options.some((item) => !item.disabled && !item.hidden)
    ) {
      options.unshift({ id: "all", label: m.s3_tern_picker_all() });
    }
    return options;
  });
  const preview = $derived(
    p.preview !== "none" &&
      node.children.some((child) => !child.props.hidden && !child.props.folded),
  );
  let pane = $state("list");
  const showPreview = $derived(preview && pane === "preview");
  const apply = $derived(
    !p.strip && !actions.some((action) => action.primary && !action.hidden),
  );

  function select(item: Props) {
    view.send(node, { ev: "select", item: item.id });
    view.focusTerminal();
  }

  function activate(item: Props | undefined) {
    if (
      !item ||
      item.disabled ||
      disabled ||
      confirm ||
      !catalogue.visible.has(label(item.id))
    )
      return;
    view.send(node, { ev: "activate", item: item.id });
    view.focusTerminal();
  }
</script>

<div
  class="surface-panel pointer-events-auto h-[min(44rem,100cqh)] max-h-[100cqh] min-w-0"
>
  <ScrollArea
    class="h-full"
    orientation="both"
    viewportClasses="overscroll-contain [&>div]:flex [&>div]:h-full [&>div]:min-w-0! [&>div]:flex-col"
  >
    <div class="heading shrink-0">
      <PickerHeader {p} {title} {act} {actions} {disabled} />
      {#if preview}
        <SegmentedControl
          class="w-full shrink-0 @3xl:hidden"
          aria-label={title}
          bind:value={
            () => pane,
            (value) => {
              pane = value;
              view.focusTerminal();
            }
          }
        >
          <SegmentedControlItem value="list"
            >{m.s3_tern_picker_list()}</SegmentedControlItem
          >
          <SegmentedControlItem value="preview"
            >{m.s3_tern_picker_preview()}</SegmentedControlItem
          >
        </SegmentedControl>
      {/if}
    </div>
    <div class="body flex min-h-44 min-w-0 flex-1">
      <div
        class={[
          "catalogue min-h-0 min-w-0 flex-1 flex-col @3xl:flex @3xl:flex-row",
          showPreview ? "hidden" : "flex",
        ]}
      >
        {#if !agents && scopes.some((item) => !item.hidden)}
          <PickerChoices
            name={m.s3_tern_picker_providers()}
            items={scopes}
            value={p.scope ?? "all"}
            rail
            {disabled}
            change={(value) => act("scope", value)}
          />
        {/if}
        <ScrollArea
          class="flex-1"
          orientation="both"
          viewportClasses="overscroll-contain [&>div]:flex [&>div]:h-full [&>div]:min-w-0! [&>div]:flex-col"
        >
          {#if p.query != null || (p.query === undefined && p.placeholder)}
            <div class="search shrink-0 px-3 py-2">
              <TernEditor {node} {view} />
            </div>
          {/if}
          {#if entries(p.tabs).length}
            <PickerChoices
              name={title}
              items={entries(p.tabs)}
              value={p.tab}
              {disabled}
              change={(value) => act("tab", value)}
            />
          {/if}
          {#if agents && scopes.some((item) => !item.hidden)}
            <PickerChoices
              name={m.s3_tern_picker_status()}
              items={scopes}
              value={p.scope ?? "all"}
              {disabled}
              change={(value) => act("scope", value)}
              filters
            />
          {/if}
          {#if p.message}
            <div
              class={[
                "shrink-0 px-3 py-2",
                p.state === "error"
                  ? "text-destructive"
                  : "text-muted-foreground",
              ]}
            >
              <TernText value={p.message} />
            </div>
          {/if}
          <div class="flex min-h-24 min-w-0 flex-1 flex-col">
            <PickerList
              {p}
              {catalogue}
              {slice}
              request={(from, to) => view.send(node, { ev: "range", from, to })}
              {disabled}
              active={view.active}
              {select}
              {activate}
            />
          </div>
        </ScrollArea>
      </div>
      {#if preview}
        <div
          class={[
            "min-w-0 @3xl:border-l",
            showPreview ? "flex-1 @3xl:flex-none" : "hidden @3xl:block",
            agents ? "@3xl:w-1/2" : "@3xl:w-2/5",
          ]}
        >
          <ScrollArea class="h-full" viewportClasses="overscroll-contain">
            <div
              class={[
                "flex flex-col gap-2 p-3 @3xl:p-4",
                agents &&
                  "[&_dl]:grid-cols-1 [&_dd]:mb-2 [&_dd]:text-sm [&_dd]:font-normal [&_dd]:whitespace-pre-wrap",
              ]}
            >
              {@render children()}
            </div>
          </ScrollArea>
        </div>
      {/if}
    </div>
    {#if p.strip && !strip.hidden}
      <div class="shrink-0 border-t px-3 py-2">
        {#if strip.label}<div class="text-sm">
            <TernText value={strip.label} />
          </div>{/if}
        {#if entries(strip.items).length}
          <PickerChoices
            items={entries(strip.items)}
            name={label(strip.label) || title}
            value={strip.selected}
            disabled={disabled || !!strip.disabled}
            change={(value) => act("strip", value)}
          />
        {/if}
      </div>
    {/if}
    <div class="footer shrink-0">
      {#if p.level && !level.hidden}
        <div class="min-w-0 flex-1 border-t">
          <ScrollArea
            orientation="horizontal"
            viewportClasses="[&>div]:px-3 [&>div]:py-1.5 @3xl:[&>div]:flex @3xl:[&>div]:items-center @3xl:[&>div]:gap-3"
          >
            <div class="detail flex min-w-0 flex-1 items-center gap-2 text-xs">
              <IconBrain
                class="size-4 shrink-0 text-muted-foreground"
                aria-hidden="true"
              />
              <span class="shrink-0 font-medium">{label(level.label)}</span>
              <span
                class="truncate font-mono text-muted-foreground"
                title={label(level.detail)}>{label(level.detail)}</span
              >
            </div>
            <PickerChoices
              items={entries(level.steps)}
              name={label(level.label) || title}
              value={level.value}
              disabled={disabled || !!level.disabled}
              change={(value) => act("level", value)}
            />
            {#if typeof level.disabled === "string"}<span
                class="text-xs text-muted-foreground">{level.disabled}</span
              >{/if}
          </ScrollArea>
        </div>
      {/if}
      {#if confirm || apply || bar.length}
        <div
          class="flex min-w-0 shrink-0 items-center justify-end gap-2 border-t px-3 py-2"
        >
          {#if confirm}
            <span class="mr-auto min-w-0"
              ><TernText value={confirm.text ?? confirm.title} /></span
            >
            <Button
              size="sm-touch"
              disabled={disabled || !!confirm.disabled}
              variant="outline"
              onclick={() => act("cancel")}>{m.s1_cancel()}</Button
            >
            <Button
              size="sm-touch"
              disabled={disabled || !!confirm.disabled}
              onclick={() => act(confirm.act ?? "confirm")}
              >{label(confirm.label) || m.s1_confirm()}</Button
            >
          {:else}
            {#if bar.length}
              <ScrollArea
                orientation="horizontal"
                viewportClasses="overscroll-contain [&>div]:flex [&>div]:items-center [&>div]:gap-2"
              >
                <PickerActions {act} actions={bar} {disabled} />
              </ScrollArea>
            {/if}
            {#if apply}
              {@const route = label(row?.title ?? row?.label ?? row?.id)}
              {#if !bar.length && !level.detail}
                <span
                  class="mr-auto min-w-0 truncate font-mono text-xs text-muted-foreground"
                  title={route}>{route}</span
                >
              {/if}
              <Button
                size="sm-touch"
                disabled={disabled || !row || !!row.disabled}
                onclick={() => activate(row)}
              >
                {p.noun === "models"
                  ? m.s3_tern_picker_apply()
                  : m.s1_confirm()}
              </Button>
            {/if}
          {/if}
        </div>
      {/if}
    </div>
  </ScrollArea>
</div>

<style>
  /* Keep confirmation and navigation reachable above a landscape keyboard.
     The outer layer measures the actual pane, including split workspaces. */
  @container (height < 29rem) and (width >= 30rem) {
    .heading {
      display: grid;
      grid-template-columns: minmax(0, 1fr) auto;
      align-items: center;
    }
    .catalogue {
      flex-direction: row;
    }
    .search {
      padding-block: 0.25rem;
    }
    .footer {
      display: flex;
      justify-content: flex-end;
    }
    .catalogue > :global([data-picker-rail]) {
      width: 5rem;
    }
    .detail {
      display: none;
    }
    .body {
      min-height: 10rem;
    }
  }
</style>
