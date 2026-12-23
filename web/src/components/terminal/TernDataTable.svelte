<script lang="ts">
  import { Badge } from "$lib/components/ui/badge";
  import { Checkbox } from "$lib/components/ui/checkbox";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import { ListButton } from "$lib/components/ui/list-button";
  import { m } from "$lib/paraglide/messages.js";
  import IconArrowUp from "~icons/tabler/arrow-up";
  import {
    entries,
    fields,
    label,
    type Props,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import { copyText } from "../../platform/clipboard";
  import { tone, type TernView } from "./tern-view";
  import {
    cellText,
    fitColumns,
    meterData,
    pickRange,
    sparkPoints,
    tableColumns,
    tableRows,
    truncateCell,
    type TableRow,
  } from "./tern-table";
  import TernDataButton from "./TernDataButton.svelte";
  import TernDataRows from "./TernDataRows.svelte";
  import TernIcon from "./TernIcon.svelte";
  import TernText from "./TernText.svelte";

  let { node, view }: { node: TernNode; view: TernView } = $props();
  const p = $derived(node.props);
  const disabled = $derived(!view.writable || !!p.disabled);
  const multi = $derived(!!p.multi);
  const check = $derived(multi && p.variant !== "bar");
  const wireRows = $derived(p.rows);
  const rows = $derived(tableRows(wireRows));
  const enabled = $derived(rows.filter((r) => !r.data.disabled));
  const wireColumns = $derived(p.cols);
  const cols = $derived(tableColumns(wireColumns, rows));
  let width = $state(0);
  let probe = $state(0);
  const shown = $derived(
    fitColumns(cols, (width || 640) - (check ? 30 : 0), probe ? probe / 10 : 8),
  );
  const tracks = $derived(
    (check ? "30px " : "") + shown.map((c) => `${c.px}px`).join(" "),
  );
  const header = $derived(cols.some((c) => label(c.data.head)));
  // The sender may echo its previous state in unrelated frames. Only a
  // different value releases an optimistic sort or pick override.
  const wireCol = $derived(label(fields(p.sort).col));
  const wireDesc = $derived(fields(p.sort).dir === "desc");
  let sort = $derived({ col: wireCol, dir: wireDesc ? "desc" : "asc" });
  const pickedIds = $derived(p.picked);
  const wirePicked = $derived(
    JSON.stringify(
      Array.isArray(pickedIds)
        ? pickedIds.filter((id) => typeof id === "string")
        : [],
    ),
  );
  let picked = $derived(new Set<string>(JSON.parse(wirePicked)));
  const all = $derived(
    enabled.length > 0 && enabled.every((r) => picked.has(r.id)),
  );
  const mixed = $derived(
    picked.size > 0 && (!all || picked.size > enabled.length),
  );
  let anchor: string | undefined;
  let menu = $state.raw<{
    row: TableRow;
    actions: string[];
    anchor: { getBoundingClientRect: () => DOMRect };
  }>();
  let menuOpen = $state(false);

  function emit(event: Props) {
    if (disabled || !view.send(node, event)) return false;
    view.focusTerminal();
    return true;
  }
  function reorder(col: string) {
    const value = {
      col,
      dir: sort.col === col && sort.dir === "asc" ? "desc" : "asc",
    };
    if (emit({ ev: "action", act: "sort", value })) sort = value;
  }
  function change(next: Set<string>) {
    if (emit({ ev: "change", value: [...next] })) picked = next;
  }
  function interact(element: HTMLElement, row: TableRow) {
    const canPick = multi || !!p.selectable;
    const menuItems: unknown = row.data.menu;
    if (
      disabled ||
      row.data.disabled ||
      (!canPick && !Array.isArray(menuItems))
    )
      return;
    function click(event: MouseEvent) {
      if (
        !canPick ||
        (event.target instanceof Element &&
          event.target.closest("[data-cell-button]"))
      )
        return;
      event.stopPropagation();
      if (event.type === "dblclick") {
        emit({ ev: "activate", item: row.id });
        return;
      }
      if (event.detail > 1) return;
      if (multi) {
        change(
          pickRange(rows, picked, event.shiftKey ? anchor : undefined, row.id),
        );
        anchor = row.id;
      }
      if (p.selectable) emit({ ev: "select", item: row.id });
    }
    function context(event: MouseEvent) {
      if (!Array.isArray(menuItems)) return;
      event.preventDefault();
      event.stopPropagation();
      const { clientX: x, clientY: y } = event;
      menu = {
        row,
        actions: menuItems.filter((act) => typeof act === "string"),
        anchor: { getBoundingClientRect: () => new DOMRect(x, y, 0, 0) },
      };
      menuOpen = true;
    }
    element.addEventListener("click", click);
    element.addEventListener("dblclick", click);
    element.addEventListener("contextmenu", context);
    return () => {
      element.removeEventListener("click", click);
      element.removeEventListener("dblclick", click);
      element.removeEventListener("contextmenu", context);
    };
  }
  function action(event: MouseEvent, button: Props, row?: TableRow) {
    event.stopPropagation();
    emit({
      ev: "action",
      act: label(button.act) || "click",
      ...(row ? { item: row.id } : { value: [...picked] }),
    });
  }
</script>

{#snippet cell(value: unknown, budget: number, col: Props, row: TableRow)}
  {@const data = fields(value)}
  {@const text = cellText(value)}
  {#if data.button}
    {@const button = fields(data.button)}
    <span data-cell-button=""
      ><TernDataButton
        props={{ ...button, size: "sm" }}
        disabled={disabled || !!row.data.disabled}
        onclick={(event) => action(event, button, row)}
      /></span
    >
  {:else if data.badge}
    {@const badge = fields(data.badge)}
    <Badge
      variant={badge.tone === "success" ||
      badge.tone === "warning" ||
      badge.tone === "info"
        ? badge.tone
        : badge.tone === "error"
          ? "destructive"
          : badge.tone === "accent"
            ? "default"
            : "secondary"}
      title={label(badge.title) || undefined}
      ><TernText value={badge.text} /></Badge
    >
  {:else if data.spark}
    {@const spark = fields(data.spark)}
    <svg
      viewBox="0 0 100 16"
      preserveAspectRatio="none"
      class={["h-4 w-full", tone(spark.tone) || "text-primary"]}
      role="img"
      aria-label={label(spark.title) || label(col.head) || label(col.id)}
    >
      <title>{label(spark.title)}</title>
      <polyline
        fill="none"
        stroke="currentColor"
        stroke-width="1.5"
        vector-effect="non-scaling-stroke"
        points={sparkPoints(spark)}
      />
    </svg>
  {:else if data.meter}
    {@const meter = meterData(fields(data.meter))}
    <div
      role="meter"
      class="flex h-1.5 w-full overflow-hidden rounded-sm bg-muted"
      data-level={meter.level}
      aria-label={meter.title || label(col.head) || label(col.id)}
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={Math.round(meter.total * 100)}
      title={meter.title}
    >
      {#each meter.parts as part, index (index)}
        <span
          class={[
            "w-(--share) bg-current",
            tone(part.token) || "text-primary",
            part.hatch && "opacity-50",
          ]}
          style:--share={`${part.value * 100}%`}
        ></span>
      {/each}
    </div>
  {:else}
    {#if data.icon}<span class={tone(data.tone) || "text-muted-foreground"}
        ><TernIcon name={label(data.icon)} /></span
      >
    {:else if data.dot}<span
        class={["size-1.5 shrink-0 rounded-full bg-current", tone(data.dot)]}
      ></span>{/if}
    <span
      class="truncate"
      title={typeof row.data.disabled === "string"
        ? row.data.disabled
        : label(data.title) || label(row.data.title) || label(text)}
      ><TernText
        value={truncateCell(
          text,
          budget - (data.dot || data.icon ? 2 : 0),
          col.truncate,
        )}
      /></span
    >
  {/if}
{/snippet}

<div
  bind:clientWidth={width}
  class="relative min-w-0 overflow-hidden text-xs"
  role="table"
  aria-label={label(p.aria) || undefined}
  aria-rowcount={rows.length + Number(header)}
  style:--tracks={tracks}
>
  <span
    aria-hidden="true"
    class="invisible absolute w-[10ch]"
    bind:clientWidth={probe}
  ></span>
  {#if header}
    <div
      role="row"
      class="grid h-7 grid-cols-(--tracks) items-center border-b font-medium text-muted-foreground"
    >
      {#if check}
        <div role="columnheader" class="flex justify-center">
          <Checkbox
            aria-label={m.tern_table_select_all()}
            disabled={disabled || !enabled.length}
            checked={all && !mixed}
            indeterminate={mixed}
            onCheckedChange={() =>
              change(
                all ? new Set<string>() : new Set(enabled.map((r) => r.id)),
              )}
          />
        </div>
      {/if}
      {#each shown as col (col.id)}
        {@const sorted = col.id === sort.col}
        <div
          role="columnheader"
          data-col={col.id}
          aria-sort={sorted
            ? sort.dir === "asc"
              ? "ascending"
              : "descending"
            : undefined}
          class={[
            "flex min-w-0 items-center overflow-hidden px-1.5",
            col.data.align === "end"
              ? "justify-end"
              : col.data.align === "center" && "justify-center",
            sorted && "text-primary",
            sorted && p.variant === "bar" && "rounded-sm bg-primary/10",
          ]}
        >
          {#if col.data.sortable}
            <ListButton
              variant="text"
              class="group flex min-w-0 items-center"
              {disabled}
              onclick={(event) => {
                event.stopPropagation();
                reorder(col.id);
              }}
            >
              <span class="truncate hover:underline"
                ><TernText value={col.data.head} /></span
              >
              <IconArrowUp
                aria-hidden="true"
                class={[
                  "size-3 shrink-0",
                  !sorted && "opacity-0 group-hover:opacity-50",
                  sorted && sort.dir === "desc" && "rotate-180",
                ]}
              />
            </ListButton>
          {:else}<span class="truncate"><TernText value={col.data.head} /></span
            >{/if}
        </div>
      {/each}
    </div>
  {/if}
  <TernDataRows {rows} table selected={p.selected}>
    {#snippet children(row, index)}
      {@const on = multi && picked.has(row.id)}
      {@const selected = row.id === p.selected}
      <div
        role="row"
        aria-rowindex={index + 1 + Number(header)}
        data-key={row.id}
        aria-selected={selected || on}
        aria-disabled={!!row.data.disabled}
        title={typeof row.data.disabled === "string"
          ? row.data.disabled
          : label(row.data.title) || undefined}
        class={[
          "relative grid h-7 grid-cols-(--tracks) items-center border-b last:border-b-0",
          !!row.data.disabled
            ? "opacity-50"
            : !disabled &&
              (p.selectable || multi) &&
              "cursor-pointer hover:bg-hover",
          (selected || on) && "bg-primary/10",
        ]}
        {@attach (element) => interact(element, row)}
      >
        {#if selected || (on && !check)}<span
            class="absolute inset-y-0 left-0 w-0.5 bg-primary"
          ></span>{/if}
        {#if check}<div role="cell" class="flex justify-center">
            <Checkbox
              aria-label={row.id}
              checked={on}
              disabled={disabled || !!row.data.disabled}
              onCheckedChange={() =>
                change(pickRange(rows, picked, undefined, row.id))}
            />
          </div>{/if}
        {#each shown as col (col.id)}
          <div
            role="cell"
            class={[
              "flex h-full min-w-0 items-center gap-1 overflow-hidden px-1.5",
              col.data.align === "end"
                ? "justify-end tabular-nums"
                : col.data.align === "center" && "justify-center",
              !!col.data.mono && "tabular-nums",
              p.variant === "bar" && col.id === sort.col && "bg-primary/5",
            ]}
          >
            {@render cell(row.cells[col.id], col.budget, col.data, row)}
          </div>
        {/each}
      </div>
    {/snippet}
  </TernDataRows>
  {#if !rows.length && p.empty}<div
      class="py-2 text-center text-muted-foreground"
    >
      <TernText value={p.empty} />
    </div>{/if}
</div>
{#if multi && picked.size}
  <div
    role="toolbar"
    class="flex flex-wrap items-center gap-2 border-t py-1 text-xs"
  >
    <span
      >{m.s6_discard_batch_selected_count({ count: String(picked.size) })}</span
    >
    {#if p.hint}<span class="text-muted-foreground"
        >· <TernText value={p.hint} /></span
      >{/if}
    {#each entries(p.bar) as button (button)}
      <TernDataButton
        props={{ ...button, size: "sm" }}
        {disabled}
        onclick={(event) => action(event, button)}
      />
    {/each}
    <div class="ml-auto">
      <TernDataButton
        props={{
          text: m.s5_clear(),
          size: "sm",
          variant: "quiet",
          keys: ["Esc"],
        }}
        {disabled}
        onclick={() => change(new Set<string>())}
      />
    </div>
  </div>
{/if}
{#if menu}
  {@const target = menu}
  <DropdownMenu.Root bind:open={menuOpen}>
    <DropdownMenu.Content
      customAnchor={target.anchor}
      align="start"
      onCloseAutoFocus={(event) => view.restoreFocus(event)}
    >
      {#each target.actions as act, index (index)}
        {#if act === "-"}<DropdownMenu.Separator />{:else}<DropdownMenu.Item
            {disabled}
            onSelect={() => emit({ ev: "action", act, item: target.row.id })}
            >{act}</DropdownMenu.Item
          >{/if}
      {/each}
      <DropdownMenu.Item
        onSelect={() =>
          void copyText(
            cols.map((c) => label(cellText(target.row.cells[c.id]))).join("\t"),
          )}>{m.tern_table_copy()}</DropdownMenu.Item
      >
    </DropdownMenu.Content>
  </DropdownMenu.Root>
{/if}
