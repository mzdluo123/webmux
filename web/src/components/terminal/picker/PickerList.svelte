<script lang="ts">
  import { ListButton } from "$lib/components/ui/list-button";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import { m } from "$lib/paraglide/messages.js";
  import {
    pickerFact,
    pickerHighlights,
    type pickerRows,
  } from "../../../domains/terminal/tern-picker";
  import {
    entries,
    fields,
    label,
    type Props,
  } from "../../../hooks/terminal/tern-document.svelte";
  import { tone } from "../tern-view";
  import TernIcon from "../TernIcon.svelte";
  import TernText from "../TernText.svelte";
  import PickerMark from "./PickerMark.svelte";

  let {
    p,
    catalogue,
    disabled,
    active,
    select,
    activate,
  }: {
    p: Props;
    catalogue: ReturnType<typeof pickerRows>;
    disabled: boolean;
    active: boolean;
    select: (item: Props) => void;
    activate: (item: Props) => void;
  } = $props();
  const columnData = $derived(p.columns);
  const columns = $derived(entries(columnData).filter((col) => !col.hidden));
  const agents = $derived(p.noun === "agents");
  const current = $derived(p.current);
  const checked = $derived(
    new Set(Array.isArray(current) ? current : [current]),
  );
  const hits = $derived(fields(p.hits));
  const selected = $derived(p.selected);
  let list = $state<HTMLDivElement>();
  $effect(() => {
    if (
      !active ||
      !list ||
      !selected ||
      !catalogue.visible.has(label(selected))
    )
      return;
    list
      .querySelector('[aria-pressed="true"]')
      ?.scrollIntoView({ block: "nearest", inline: "nearest" });
  });
</script>

{#snippet facts(item?: Props)}
  {#each columns as column (column)}
    {@const value = item ? fields(item.facts)[label(column.id)] : column.head}
    <span
      class={[
        "shrink-0 truncate text-right text-xs tabular-nums",
        column.format === "text"
          ? "w-2/5"
          : column.format === "price" || column.format === "dim"
            ? "w-16"
            : "w-10",
        column.priority === 1 && "hidden @lg/list:block",
        column.priority === 2 &&
          column.format !== "text" &&
          "hidden @md/list:block",
        item && value == null && "text-muted-foreground",
      ]}
      title={label(value)}
      ><TernText value={pickerFact(value ?? "–", column.format)} /></span
    >
  {/each}
{/snippet}

<div
  class="@container/list flex min-h-0 min-w-0 flex-1 flex-col"
  bind:this={list}
>
  {#if columns.length && (!agents || (typeof p.total === "number" && p.total !== catalogue.visible.size))}
    <div
      class="flex shrink-0 items-center gap-2 border-b px-3 py-1.5 text-xs font-medium text-muted-foreground"
    >
      <span class="min-w-0 flex-1 truncate tabular-nums"
        >{catalogue.visible.size}{typeof p.total === "number" &&
        p.total !== catalogue.visible.size
          ? ` / ${p.total}`
          : ""}
        {label(p.noun)}</span
      >
      {#if !agents}{@render facts()}{/if}
    </div>
  {/if}
  <ScrollArea
    class="flex-1"
    orientation="both"
    viewportClasses="overscroll-contain [&>div]:min-w-0!"
  >
    {#if catalogue.visible.size}
      {#each catalogue.rows as row (row.key)}
        {@const item = row.item}
        {#if row.group}
          <div
            class="flex items-center gap-2 px-3 pt-3 pb-1 text-xs font-semibold text-muted-foreground"
          >
            {#if item.group === "recent"}<TernIcon name="history" />{/if}
            <TernText value={item.label ?? item.group} />
            {#if typeof item.count === "number"}<span
                class="font-normal tabular-nums">{item.count}</span
              >{/if}
          </div>
        {:else}
          {@const name = label(item.label ?? item.id)}
          {@const isCurrent = checked.has(item.id)}
          {@const highlight = hits[label(item.id)]}
          <ListButton
            variant="navigation"
            {disabled}
            aria-label={name}
            aria-pressed={item.id === selected}
            aria-current={isCurrent ? "true" : undefined}
            title={label(item.disabled) || label(item.title) || name}
            onclick={(event) => {
              if (event.detail < 2) select(item);
            }}
            ondblclick={() => activate(item)}
          >
            {#if item.icon || item.mark}<span class="hidden @xs/list:block"
                ><PickerMark {item} /></span
              >{/if}
            <span
              class={[
                "flex min-w-0 flex-1 flex-col gap-0.5",
                !!item.disabled && "text-muted-foreground",
              ]}
            >
              <span class="flex min-w-0 items-center gap-1">
                <span
                  class={[
                    "min-w-0 truncate",
                    !!item.mono && p.noun !== "models" && "font-mono",
                  ]}
                >
                  <TernText
                    value={pickerHighlights(name, highlight) ??
                      item.label ??
                      item.id}
                  />
                </span>
                {#if isCurrent}<span
                    class="shrink-0 text-success"
                    title={m.s3_tern_picker_current()}
                    ><TernIcon name="check" /></span
                  >{/if}
              </span>
              {#if item.detail}<span
                  class={[
                    "text-xs font-normal wrap-anywhere text-muted-foreground",
                    agents && "line-clamp-2",
                  ]}
                  title={agents ? label(item.detail) : undefined}
                  ><TernText value={item.detail} /></span
                >{/if}
              {#if item.badges || item.chips}
                <span
                  class="flex min-w-0 items-center gap-1 overflow-hidden text-xs font-normal text-muted-foreground"
                >
                  {#each entries(item.badges) as badge (badge)}
                    <span
                      class={["rounded-sm border px-1", tone(badge.tone)]}
                      title={label(badge.title)}
                      ><TernText value={badge.text} /></span
                    >
                  {/each}
                  {#each entries(item.chips) as chip (chip)}
                    <span
                      class={[
                        "rounded-sm bg-muted px-1",
                        !!chip.on && "font-medium text-foreground",
                        !!chip.auto && "hidden italic @lg/list:inline",
                      ]}
                      title={label(chip.title ?? chip.dot)}
                      ><TernText value={chip.text} /></span
                    >
                  {/each}
                </span>
              {/if}
              {#if agents && columns.length}
                <span
                  class="mt-1 flex flex-wrap gap-x-3 gap-y-1 text-xs font-normal tabular-nums"
                >
                  {#each columns as column (column)}
                    {@const value = fields(item.facts)[label(column.id)]}
                    {#if value != null}
                      <span class="inline-flex gap-1">
                        <span class="text-muted-foreground"
                          ><TernText value={column.head} /></span
                        >
                        <TernText value={pickerFact(value, column.format)} />
                      </span>
                    {/if}
                  {/each}
                </span>
              {/if}
              {#if typeof item.disabled === "string"}<span
                  class="text-xs text-warning">{item.disabled}</span
                >{/if}
            </span>
            {#if !agents}{@render facts(item)}{/if}
          </ListButton>
        {/if}
      {/each}
    {:else}
      <div class="p-4 text-sm text-muted-foreground">
        <TernText value={p.empty} />
      </div>
    {/if}
  </ScrollArea>
</div>
