<script lang="ts">
  import { onMount } from "svelte";
  import { m } from "$lib/paraglide/messages.js";
  import * as NavigationMenu from "$lib/components/ui/navigation-menu";
  import { observeStickyHeaderOffset } from "../../hooks/shared/sticky-header";

  let {
    sections,
    active,
    onselect,
  }: {
    sections: readonly { id: string; label: string }[];
    active: string;
    onselect: (id: string) => void;
  } = $props();

  let navigation: HTMLElement;
  let vertical = $state(false);
  let links: HTMLDivElement | null = null;
  let more = $state({ start: false, end: false });

  function updateEdges() {
    if (!links) return;
    more = {
      start: links.scrollLeft > 1,
      end: links.scrollLeft + links.clientWidth < links.scrollWidth - 1,
    };
  }

  function revealActiveLink(id: string) {
    if (!links || vertical) return;
    const link = links.querySelector<HTMLAnchorElement>(`a[href="#${id}"]`);
    if (!link) return;
    const item = link.getBoundingClientRect();
    const strip = links.getBoundingClientRect();
    if (item.left < strip.left) links.scrollLeft -= strip.left - item.left;
    else if (item.right > strip.right)
      links.scrollLeft += item.right - strip.right;
    updateEdges();
  }

  $effect(() => {
    const id = active;
    revealActiveLink(id);
  });

  onMount(() => {
    const desktop = matchMedia("(min-width: 1024px)");
    const syncLayout = () => {
      vertical = desktop.matches;
      updateEdges();
    };
    syncLayout();
    const stopOffset = observeStickyHeaderOffset((height) => {
      navigation.style.top = height ? `${height}px` : "";
    });
    const observer = new ResizeObserver(updateEdges);
    if (links) observer.observe(links);
    desktop.addEventListener("change", syncLayout);
    window.addEventListener("resize", updateEdges);
    return () => {
      observer.disconnect();
      stopOffset();
      desktop.removeEventListener("change", syncLayout);
      window.removeEventListener("resize", updateEdges);
    };
  });
</script>

<div bind:this={navigation} class="settings-navigation">
  <p
    class="mb-2 hidden px-3 text-xs font-medium text-muted-foreground lg:block"
  >
    {m.s2_settings_sections()}
  </p>
  <div
    bind:this={links}
    class="settings-links"
    data-more-start={more.start ? "" : undefined}
    data-more-end={more.end ? "" : undefined}
    onscroll={updateEdges}
  >
    <NavigationMenu.Root
      aria-label={m.s2_settings_sections()}
      layout="sections"
      viewport={false}
      orientation={vertical ? "vertical" : "horizontal"}
    >
      <NavigationMenu.List layout="sections">
        {#each sections as section (section.id)}
          <NavigationMenu.Item>
            <NavigationMenu.Link
              href={`#${section.id}`}
              variant="section"
              active={active === section.id}
              aria-current={active === section.id ? "page" : undefined}
              onclick={(event) => {
                event.preventDefault();
                onselect(section.id);
              }}>{section.label}</NavigationMenu.Link
            >
          </NavigationMenu.Item>
        {/each}
      </NavigationMenu.List>
    </NavigationMenu.Root>
  </div>
</div>

<style>
  .settings-navigation {
    position: sticky;
    top: 0;
    z-index: 10;
    min-width: 0;
    align-self: start;
    padding-block: 0.5rem 0;
    border-bottom: 1px solid var(--border);
    background: var(--background);
  }
  .settings-links {
    overflow-x: auto;
    padding-inline: 0.125rem;
    scrollbar-width: thin;
  }
  .settings-links[data-more-start] {
    mask-image: linear-gradient(to right, transparent, #000 1.75rem);
  }
  .settings-links[data-more-end] {
    mask-image: linear-gradient(to left, transparent, #000 1.75rem);
  }
  .settings-links[data-more-start][data-more-end] {
    mask-image: linear-gradient(
      to right,
      transparent,
      #000 1.75rem,
      #000 calc(100% - 1.75rem),
      transparent
    );
  }
  @media (min-width: 1024px) {
    .settings-links {
      mask-image: none !important;
    }
    .settings-navigation {
      top: 1rem;
      margin-top: 2rem;
      padding-block: 0;
      border-bottom: 0;
    }
  }
</style>
