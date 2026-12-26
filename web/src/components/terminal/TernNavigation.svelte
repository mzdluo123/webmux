<script lang="ts">
  import IconCollapse from "~icons/tabler/layout-sidebar-left-collapse";
  import IconExpand from "~icons/tabler/layout-sidebar-left-expand";
  import IconList from "~icons/tabler/list-numbers";
  import IconX from "~icons/tabler/x";
  import { Button } from "$lib/components/ui/button";
  import * as Drawer from "$lib/components/ui/drawer";
  import { ListButton } from "$lib/components/ui/list-button";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import { m } from "$lib/paraglide/messages.js";
  import type { TernNode } from "../../hooks/terminal/tern-document.svelte";

  let {
    main,
    root,
    wide,
  }: {
    main: TernNode;
    root: HTMLElement | undefined;
    wide: boolean;
  } = $props();

  // Only descend through transcript groups, not tool output or embedded chats.
  const turns = $derived.by(() => {
    const result: TernNode[] = [];
    function visit(node: TernNode) {
      if (node.props.hidden || node.props.folded) return;
      const role = node.props.role;
      if (role === "omp.user") result.push(node);
      else if (node === main || role === "omp.compact" || role === "omp.block")
        node.children.forEach(visit);
    }
    visit(main);
    return result;
  });

  function summary(node: TernNode) {
    const prompt = node.children.find(
      (child) =>
        child.kind === "md" && !child.props.hidden && !child.props.folded,
    )?.props.text;
    if (typeof prompt !== "string") return "";
    const text = prompt
      .trimStart()
      .slice(0, 160)
      .replace(/\s+/g, " ")
      .trimEnd();
    return text.replace(/^(.{80}).+$/u, "$1…");
  }

  let collapsed = $state(false);
  let active = $state<string>();
  let list = $state<HTMLElement | null>(null);
  let selectedTop: number | undefined;

  function jump(turn: TernNode) {
    const pane = root?.querySelector<HTMLElement>("[data-transcript]");
    const target = pane?.querySelector<HTMLElement>(
      `[data-tern-id="${CSS.escape(turn.id)}"]`,
    );
    if (!pane || !target) return;
    pane.scrollTop +=
      target.getBoundingClientRect().top - pane.getBoundingClientRect().top;
    // Several short turns can share the same clamped scroll position at the end.
    selectedTop = pane.scrollTop;
    active = turn.id;
  }

  $effect(() => {
    const pane = root?.querySelector<HTMLElement>("[data-transcript]");
    if (!pane || !list || !turns.length) return;
    const ids = new Set(turns.map((turn) => turn.id));
    const cards: HTMLElement[] = [];
    for (const card of pane.querySelectorAll<HTMLElement>(
      '[data-tern-role="omp.user"]',
    )) {
      if (ids.has(card.dataset.ternId!)) cards.push(card);
    }
    const track = () => {
      if (!pane.clientHeight) return;
      if (selectedTop === pane.scrollTop && active && ids.has(active)) return;
      selectedTop = undefined;
      const bottom = pane.scrollHeight - pane.clientHeight;
      let low = 0;
      let high = cards.length;
      if (pane.scrollTop >= bottom - 1) low = high;
      else {
        const line = pane.getBoundingClientRect().top + pane.clientHeight / 4;
        while (low < high) {
          const mid = (low + high) >>> 1;
          if (cards[mid]!.getBoundingClientRect().top <= line) low = mid + 1;
          else high = mid;
        }
      }
      active = cards[Math.max(0, low - 1)]?.dataset.ternId;
    };
    const observer = new ResizeObserver(track);
    observer.observe(pane);
    if (pane.firstElementChild) observer.observe(pane.firstElementChild);
    pane.addEventListener("scroll", track, { passive: true });
    return () => {
      observer.disconnect();
      pane.removeEventListener("scroll", track);
    };
  });

  $effect(() => {
    if (!list || !active) return;
    const row = list.querySelector<HTMLElement>('[aria-current="true"]');
    row?.scrollIntoView({ block: "nearest", inline: "nearest" });
  });
</script>

{#snippet navigation()}
  <ScrollArea
    class={wide ? "shrink" : "flex-1"}
    viewportClasses="overscroll-contain"
    bind:viewportRef={list}
  >
    <nav aria-label={m.tern_navigation()} class="space-y-1 p-2">
      {#each turns as turn, index (turn)}
        {@const number = m.tern_turn_number({ number: index + 1 })}
        {@const text = summary(turn)}
        {#snippet item(attrs: Record<string, unknown>)}
          <ListButton
            {...attrs}
            variant="option"
            aria-current={turn.id === active ? "true" : undefined}
            aria-label={text ? `${number} ${text}` : number}
            title={text || number}
          >
            <span class="shrink-0 text-xs text-muted-foreground tabular-nums">
              {index + 1}
            </span>
            <span class="line-clamp-2 min-w-0">{text || number}</span>
          </ListButton>
        {/snippet}
        {#if wide}
          {@render item({ onclick: () => jump(turn) })}
        {:else}
          <Drawer.Close onclick={() => jump(turn)}>
            {#snippet child({ props })}{@render item(props)}{/snippet}
          </Drawer.Close>
        {/if}
      {/each}
    </nav>
  </ScrollArea>
{/snippet}

{#if turns.length}
  {#if wide}
    <div
      data-tern-navigation={collapsed ? undefined : ""}
      class={collapsed
        ? "absolute top-2 left-2 z-10"
        : "absolute top-0 left-0 z-10 flex max-h-full w-56 flex-col py-4 font-sans"}
    >
      <div
        class={collapsed ? "" : "flex items-center justify-between pr-2 pl-4"}
      >
        {#if !collapsed}
          <span class="font-semibold">{m.tern_navigation()}</span>
        {/if}
        <Button
          data-tern-navigation-trigger
          variant="quiet"
          size="icon-touch-sm"
          aria-expanded={!collapsed}
          aria-label={collapsed
            ? m.tern_navigation()
            : m.tern_collapse_navigation()}
          title={collapsed ? m.tern_navigation() : m.tern_collapse_navigation()}
          onclick={() => (collapsed = !collapsed)}
        >
          {#if collapsed}
            <IconExpand aria-hidden="true" />
          {:else}
            <IconCollapse aria-hidden="true" />
          {/if}
        </Button>
      </div>
      {#if !collapsed}{@render navigation()}{/if}
    </div>
  {:else}
    <Drawer.Root direction="left" noBodyStyles>
      <Drawer.Trigger>
        {#snippet child({ props })}
          <Button
            {...props}
            data-tern-navigation-trigger
            variant="ghost"
            size="icon-touch-sm"
            aria-label={m.tern_navigation()}
            title={m.tern_navigation()}
          >
            <IconList aria-hidden="true" />
          </Button>
        {/snippet}
      </Drawer.Trigger>
      <Drawer.Content class="w-80 max-w-[85vw]">
        <div class="flex items-center justify-between pt-2 pr-2 pl-4">
          <Drawer.Title>{m.tern_navigation()}</Drawer.Title>
          <Drawer.Close>
            {#snippet child({ props })}
              <Button
                {...props}
                variant="ghost"
                size="icon-touch-sm"
                aria-label={m.s1_close()}
                title={m.s1_close()}
              >
                <IconX aria-hidden="true" />
              </Button>
            {/snippet}
          </Drawer.Close>
        </div>
        {@render navigation()}
      </Drawer.Content>
    </Drawer.Root>
  {/if}
{/if}
