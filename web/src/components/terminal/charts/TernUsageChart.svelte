<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import {
    entries,
    label,
    type Props,
  } from "../../../hooks/terminal/tern-document.svelte";
  import { tone } from "../tern-view";

  let { props, width }: { props: Props; width: number } = $props();

  type Sample = { row: number; col: number; value: number; tip: string };
  const spark = $derived(props.kind === "spark");
  const data = $derived.by(() => {
    const samples: Sample[] = [];
    let columns = 0;
    let peak = 0;
    if (spark) {
      for (const { value, title } of entries(props.series)) {
        if (typeof value !== "number" || !Number.isFinite(value)) continue;
        peak = Math.max(peak, value);
        samples.push({ row: 0, col: columns++, value, tip: label(title) });
      }
      return { samples, columns, rows: 1, peak };
    }

    const cells = Array.isArray(props.cells) ? props.cells : [];
    const tips = Array.isArray(props.tips) ? props.tips : [];
    for (const [row, days] of cells.entries()) {
      if (!Array.isArray(days)) continue;
      columns = Math.max(columns, days.length);
      for (const [col, value] of days.entries()) {
        // A null date is outside the calendar, not a day with zero activity.
        if (typeof value !== "number" || !Number.isFinite(value)) continue;
        samples.push({ row, col, value, tip: label(tips[row]?.[col]) });
      }
    }
    // The wire matrix is weekday-major; inspect it in chronological order.
    samples.sort((a, b) => a.col - b.col || a.row - b.row);
    return { samples, columns, rows: cells.length, peak: 1 };
  });
  const legend = $derived(!spark && data.rows === 1 && !props.tips);
  const rowLabels = $derived(Array.isArray(props.rows) ? props.rows : []);
  const left = $derived(rowLabels.length ? 16 : 0);
  const top = $derived(Array.isArray(props.cols) ? 20 : 0);
  const plotWidth = $derived(
    spark ? 96 : legend ? data.columns * 13 : Math.max(width, left + 1),
  );
  const step = $derived((plotWidth - left) / data.columns);
  const rowHeight = $derived(spark ? 28 : Math.max(10, Math.min(18, step)));
  const height = $derived(top + rowHeight * data.rows);
  const months = $derived.by(() => {
    const result: { x: number; text: string }[] = [];
    let end = left;
    for (const { at, label: text } of entries(props.cols)) {
      if (typeof at !== "number" || typeof text !== "string") continue;
      const size = text.length * 8;
      const x = Math.min(plotWidth - size, left + at * step);
      if (x < end) continue;
      result.push({ x, text });
      end = x + size + 4;
    }
    return result;
  });

  let index = $state<number>();
  let inspecting = $state(false);
  const current = $derived(
    Math.min(index ?? Infinity, data.samples.length - 1),
  );
  const selected = $derived(data.samples[current]);
  const name = $derived(
    label(props.aria ?? props.summary ?? props.title) ||
      m.s3_usage_dialog_title(),
  );

  function inspect(event: PointerEvent) {
    const target = event.target;
    if (!(target instanceof SVGElement) || !target.dataset.sample) return;
    index = Number(target.dataset.sample);
    inspecting = true;
  }

  function navigate(event: KeyboardEvent) {
    if (event.key === "Home") index = 0;
    else if (event.key === "End") index = undefined;
    else if (event.key === "ArrowLeft") index = Math.max(0, current - 1);
    else if (event.key === "ArrowRight") index = current + 1;
    else if (event.key === "ArrowDown")
      index = Math.max(0, current - data.rows);
    else if (event.key === "ArrowUp") index = current + data.rows;
    else return;
    event.preventDefault();
    event.stopPropagation();
    inspecting = true;
  }
</script>

{#snippet plot()}
  <svg
    viewBox={`0 0 ${plotWidth} ${height}`}
    class={["block w-full", tone(props.token)]}
    aria-hidden="true"
  >
    <g class="fill-muted-foreground font-mono">
      {#each months as month (month.x)}
        <text x={month.x} y="12">{month.text}</text>
      {/each}
      {#each rowLabels as text, row (row)}
        <text y={top + (row + 0.5) * rowHeight} dominant-baseline="central"
          >{label(text)}</text
        >
      {/each}
    </g>
    {#each data.samples as point, i (i)}
      {@const bar = spark
        ? Math.max(2, (point.value / (data.peak || 1)) * height)
        : rowHeight - 2}
      <rect
        data-sample={i}
        x={left + point.col * step + step * 0.08}
        y={spark ? height - bar : top + point.row * rowHeight + 1}
        width={step * 0.84}
        height={bar}
        rx={spark ? 1 : 2}
        class={[
          point.value > 0 ? "fill-current" : "fill-muted-foreground/20",
          !legend && inspecting && i === current && "stroke-foreground",
        ]}
        fill-opacity={spark || !point.value
          ? 1
          : Math.min(1, Math.max(0, point.value))}
      />
      {#if spark}
        <rect
          data-sample={i}
          x={point.col * step}
          width={step}
          {height}
          fill="transparent"
        />
      {/if}
    {/each}
  </svg>
{/snippet}

{#if !selected}
  <span class="text-muted-foreground">{m.s3_tern_chart_empty()}</span>
{:else if legend}
  <div class="w-16 max-w-full">{@render plot()}</div>
{:else}
  <div
    class={[
      "relative max-w-full cursor-crosshair rounded-sm focus-visible:outline-2 focus-visible:outline-ring",
      spark ? "w-24" : "w-full",
    ]}
    role="slider"
    aria-label={name}
    aria-valuemin={0}
    aria-valuemax={data.samples.length - 1}
    aria-valuenow={current}
    aria-valuetext={selected.tip || String(selected.value)}
    tabindex="0"
    onpointerover={inspect}
    onpointerdown={inspect}
    onpointerleave={(event) => {
      if (event.pointerType === "mouse") inspecting = false;
    }}
    onfocus={() => (inspecting = true)}
    onblur={() => (inspecting = false)}
    onkeydown={navigate}
  >
    {@render plot()}
    {#if inspecting}
      <div
        role="tooltip"
        class="pointer-events-none absolute inset-x-0 top-full z-10 mx-auto mt-1 w-fit max-w-full rounded-md border bg-popover px-2 py-1 text-center text-xs wrap-anywhere text-popover-foreground shadow-sm"
      >
        {selected.tip || selected.value}
      </div>
    {/if}
  </div>
{/if}
