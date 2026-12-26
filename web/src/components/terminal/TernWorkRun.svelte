<script lang="ts">
  import type { Snippet } from "svelte";
  import { SvelteSet } from "svelte/reactivity";
  import IconChevronRight from "~icons/tabler/chevron-right";
  import { ListButton } from "$lib/components/ui/list-button";
  import { m } from "$lib/paraglide/messages.js";
  import {
    label,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import type { groupSteps } from "./omp-work";
  import { shortDuration } from "./TernElapsed.svelte";
  import TernIcon from "./TernIcon.svelte";
  import TernWork from "./TernWork.svelte";
  import { gesture, tone, type TernView } from "./tern-view";
  import IconStar from "~icons/tabler/star";

  type Run = ReturnType<typeof groupSteps>[number];
  let {
    group,
    tree,
    view,
  }: { group: Run; tree: Snippet<[TernNode]>; view: TernView } = $props();
  // A job receipt can open a thread inside a step older than the last five.
  let revealed = $derived.by(() => {
    const target = view.current?.reveal?.node;
    for (let n = target; n; n = n.parent) {
      if (n.parent === group.first.parent) return n;
    }
    return undefined;
  });
  let all = $state(false);
  const working = $derived(group.working && !view.current?.closed);
  const opened = new SvelteSet<TernNode>();
  const earlier = $derived(Math.max(0, group.steps.length - 5));
  const expandedRun = $derived(
    all ||
      (!!revealed &&
        group.steps.some((s, index) => index < earlier && s.node === revealed)),
  );
  const visible = $derived(
    expandedRun || !earlier ? group.steps : group.steps.slice(earlier),
  );
  function icon(step: Run["steps"][number]) {
    const p = step.node.props;
    return step.thoughts.length
      ? "thinking"
      : label(p.icon) || (p.name === "bash" ? "bash" : "tool");
  }
</script>

{#snippet changes(stats: { added: number; removed: number })}
  {#if stats.added}<span class="text-xs text-success">+{stats.added}</span>{/if}
  {#if stats.removed}<span class="text-xs text-destructive"
      >−{stats.removed}</span
    >{/if}
{/snippet}

<div class="flex min-w-0 flex-col text-muted-foreground">
  {#each group.shots as shot (shot)}{@render tree(shot)}{/each}
  <ListButton
    variant="compact-row"
    aria-expanded={expandedRun}
    onclick={() => {
      all = !expandedRun;
      if (!all) revealed = undefined;
    }}
  >
    <span class="text-sm tabular-nums"
      >{working
        ? m.s3_row_status_working()
        : group.took
          ? m.tern_worked({ time: shortDuration(group.took) })
          : m.s3_tool_group_steps({ count: String(group.steps.length) })}</span
    >
    {@render changes(group)}
    {#if !expandedRun && earlier}
      {#each group.steps.slice(Math.max(0, earlier - 3), earlier) as step (step.node)}<TernIcon
          name={icon(step)}
        />{/each}
      <span class="text-xs">+{earlier}</span>
    {/if}
    <IconChevronRight
      class={expandedRun ? "size-4 rotate-90" : "size-4"}
      aria-hidden="true"
    />
  </ListButton>
  {#each visible as step (step.node)}
    {@const node = step.node}
    {@const p = node.props}
    {@const now = working && step === group.steps.at(-1)}
    {@const expanded = opened.has(node) || revealed === node}
    {@const spotlight = step.notes.find(
      (note) => note.props.role === "omp.tool.spotlight",
    )}
    {@const command = label(p.command) || label(p.target)}
    {@const title = label(p.title ?? p.head ?? p.name) || node.kind}
    {@const summary = step.thoughts.length
      ? step.took
        ? m.tern_thought({ time: shortDuration(step.took) })
        : m.s3_tool_thought()
      : label(p.intent) ||
        (command && command !== title ? `${title} ${command}` : title)}
    {@const access =
      p.access === "write"
        ? m.tern_write()
        : p.access === "execute"
          ? m.tern_execute()
          : ""}
    {#if !now}
      <div class="flex min-w-0 items-center gap-1">
        <ListButton
          variant="compact-row"
          aria-expanded={expanded}
          title={[
            command || summary,
            step.took ? shortDuration(step.took) : "",
            access,
          ]
            .filter(Boolean)
            .join(" · ")}
          onclick={() => {
            if (expanded) {
              opened.delete(node);
              if (revealed === node) revealed = undefined;
            } else opened.add(node);
          }}
        >
          <span class={["relative shrink-0", tone(p.status)]}>
            <TernIcon name={icon(step)} />
            {#if access}<span
                class={[
                  "absolute -right-0.5 -bottom-0.5 size-2 rounded-full ring-1 ring-background",
                  p.access === "write" ? "bg-warning" : "bg-primary",
                ]}><span class="sr-only">{access}</span></span
              >{/if}
          </span>
          <span class="min-w-0 truncate text-sm">{summary}</span>
          {@render changes(step)}
          {#if p.status === "failed" || p.status === "error"}<span
              class="text-xs text-destructive">{m.s3_tool_status_failed()}</span
            >{:else if p.status === "cancelled"}<span class="text-xs"
              >{m.s3_tool_status_cancelled()}</span
            >{/if}
        </ListButton>
        {#if spotlight}
          <ListButton
            variant="row"
            disabled={!view.writable}
            title={label(spotlight.props.title) || m.tern_spotlight()}
            aria-label={m.tern_spotlight()}
            onclick={() => gesture(view, spotlight)}
          >
            <IconStar class="size-4" aria-hidden="true" />
            {label(spotlight.props.text ?? spotlight.props.spans)}
          </ListButton>
        {/if}
      </div>
    {/if}
    {#if now || expanded}
      <div class={["min-w-0 text-foreground", !now && "ml-3 border-l pl-3"]}>
        {#if step.thoughts.length}
          {#each step.thoughts as thought (thought)}
            {#if now || thought.kind !== "section"}{@render tree(
                thought,
              )}{:else}<TernWork node={thought} {tree} {view} inStep />{/if}
          {/each}
        {:else if now || p.preview || node.kind === "col" || revealed === node}
          {@render tree(node)}
        {:else}
          <TernWork {node} {tree} {view} inStep />
        {/if}
        {#each step.notes as note (note)}
          {#if now || note.props.role !== "omp.tool.spotlight"}{@render tree(
              note,
            )}{/if}
        {/each}
      </div>
    {/if}
  {/each}
</div>
