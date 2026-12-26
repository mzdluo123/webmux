<script lang="ts">
  import type { Snippet } from "svelte";
  import { m } from "$lib/paraglide/messages.js";
  import { ternChart } from "../../../domains/terminal/tern-chart";
  import {
    label,
    type TernNode,
  } from "../../../hooks/terminal/tern-document.svelte";
  import type { TernView } from "../tern-view";
  import TernUsageChart from "./TernUsageChart.svelte";

  let {
    node,
    view,
    children,
  }: { node: TernNode; view: TernView; children?: Snippet } = $props();
  const chartId = $props.id();
  let width = $state(320);
  let hover = $state<string | number>();
  let focus = $state<string | number>();
  const chart = $derived(ternChart(node.props, width));
  const disabled = $derived(!view.writable || !!node.props.disabled);
  const xLabel = $derived(label(node.props.xLabel));
  const yLabel = $derived(label(node.props.yLabel));
  const preview = $derived(
    chart.points.find((point) => point.id === (focus ?? hover)) ??
      chart.selected,
  );
  const colors = [
    "var(--primary)",
    "var(--info)",
    "var(--warning)",
    "var(--destructive)",
    "var(--chart-2)",
    "var(--muted-foreground)",
    "var(--chart-4)",
    "var(--chart-1)",
    "var(--foreground)",
    "var(--chart-3)",
  ];

  type Marker = (typeof chart.points)[number];

  function select(point: Marker) {
    if (disabled || point.disabled || typeof point.id !== "string") return;
    view.send(node, { ev: "select", item: point.id });
    view.focusTerminal();
  }

  function keydown(event: KeyboardEvent, point: Marker) {
    if (event.key !== "Enter" && event.key !== " ") return;
    event.preventDefault();
    event.stopPropagation();
    if (!event.repeat) select(point);
  }
</script>

<figure class="min-w-0 w-full text-xs tabular-nums" bind:clientWidth={width}>
  {#if node.props.kind === "heatmap" || node.props.kind === "spark"}
    <TernUsageChart props={node.props} {width} />
  {:else if chart.points.length}
    <div
      class="flex flex-wrap items-center gap-x-3 gap-y-1 text-muted-foreground"
    >
      {#each chart.palette as [group, index] (group)}
        <span class="flex min-w-0 items-center gap-1 wrap-anywhere">
          <svg class="size-3 shrink-0" aria-hidden="true">
            <circle cx="6" cy="6" r="4" fill={colors[index % colors.length]} />
          </svg>
          {group}
        </span>
      {/each}
      {#if chart.frontier.length > 1}
        <span class="flex items-center gap-1">
          <svg class="h-3 w-4" aria-hidden="true">
            <path d="M0 6H16" class="stroke-primary" stroke-width="2" />
          </svg>
          {m.s3_tern_chart_frontier()}
        </span>
      {/if}
    </div>
    <div
      class="mt-2 flex justify-between gap-2 font-mono text-muted-foreground"
    >
      <span class="wrap-anywhere">{yLabel} ↑</span>
      <span class="wrap-anywhere">{xLabel} →</span>
    </div>
    <svg
      role="group"
      aria-label={label(node.props.aria ?? node.props.title) ||
        [xLabel, yLabel].filter(Boolean).join(" · ") ||
        m.s3_tern_chart_frontier()}
      class="block w-full font-mono"
      viewBox={`0 0 ${chart.left + chart.plotWidth} ${chart.height + 20}`}
    >
      <g transform={`translate(${chart.left},0)`}>
        <g aria-hidden="true" class="fill-muted-foreground">
          {#each chart.yTicks as tick (tick.y)}
            <line
              x2={chart.plotWidth}
              y1={tick.y}
              y2={tick.y}
              class="stroke-border"
            />
            <text
              x="-8"
              y={tick.y}
              text-anchor="end"
              dominant-baseline="central"
              textLength={tick.label.length > 8 ? 64 : undefined}
              lengthAdjust="spacingAndGlyphs">{tick.label}</text
            >
          {/each}
          {#each chart.xTicks as tick (tick.x)}
            <line
              x1={tick.x}
              x2={tick.x}
              y2={chart.height}
              class="stroke-border"
              stroke-dasharray="3 4"
            />
            <text x={tick.center} y={chart.height + 14} text-anchor="middle"
              >{tick.label}</text
            >
          {/each}
          {#if chart.frontier.length > 1}
            <polyline
              points={chart.frontier.map((p) => `${p.cx},${p.cy}`).join(" ")}
              class="fill-none stroke-primary"
              stroke-width="2"
              stroke-linejoin="round"
            />
          {/if}
          {#each chart.points as point (point.id)}
            {#if point.cx !== point.marker.x || point.cy !== point.marker.y}
              <line
                x1={point.cx}
                y1={point.cy}
                x2={point.marker.x}
                y2={point.marker.y}
                class="stroke-muted-foreground/40"
              />
              <circle cx={point.cx} cy={point.cy} r="2" />
            {/if}
          {/each}
          {#each chart.labels as caption (caption.id)}
            <text
              x={caption.x}
              y={caption.y}
              text-anchor="middle"
              dominant-baseline="central"
              textLength={caption.width}
              lengthAdjust="spacingAndGlyphs"
              paint-order="stroke"
              stroke-width="3"
              class={[
                "stroke-background",
                caption.id === chart.selected?.id &&
                  "fill-foreground font-semibold",
              ]}>{caption.text}</text
            >
          {/each}
        </g>
        {#each chart.points as point, index (point.id)}
          <g
            role="button"
            data-point-id={point.id}
            aria-label={point.label}
            aria-describedby={`${chartId}-${index}`}
            aria-disabled={disabled || point.disabled}
            aria-current={chart.selected === point}
            tabindex="0"
            transform={`translate(${point.marker.x},${point.marker.y})`}
            class={[
              "group outline-none",
              !disabled && !point.disabled && "cursor-pointer",
            ]}
            onpointerenter={() => (hover = point.id)}
            onpointerleave={() => (hover = undefined)}
            onfocus={() => (focus = point.id)}
            onblur={() => (focus = undefined)}
            onclick={(event) => {
              event.stopPropagation();
              select(point);
            }}
            onkeydown={(event) => keydown(event, point)}
          >
            <title id={`${chartId}-${index}`}>{point.details}</title>
            <circle r="12" fill="transparent" />
            <circle
              r={point.radius}
              fill={colors[point.color % colors.length]}
              class={[
                "stroke-background",
                chart.frontier.length > 0 &&
                  !point.frontier &&
                  chart.selected !== point &&
                  "opacity-50 group-hover:opacity-100 group-focus-visible:opacity-100",
              ]}
            />
            <circle
              r={point.radius + 3}
              class={[
                "fill-none stroke-2 group-focus-visible:stroke-ring group-hover:stroke-foreground",
                chart.selected === point
                  ? "stroke-foreground"
                  : "stroke-transparent",
              ]}
            />
          </g>
        {/each}
      </g>
    </svg>
    <figcaption class="mt-1 min-h-8 wrap-anywhere text-muted-foreground">
      {preview?.details ?? ""}
    </figcaption>
  {:else}
    <figcaption class="py-4 text-center text-muted-foreground">
      {m.s3_tern_chart_empty()}
    </figcaption>
  {/if}
  {@render children?.()}
</figure>
