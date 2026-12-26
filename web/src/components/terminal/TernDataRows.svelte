<script lang="ts" generics="T extends {id:string}">
  import type { Snippet } from "svelte";
  let {
    rows,
    children,
    selected,
    stride = 28,
    table = false,
  }: {
    rows: T[];
    children: Snippet<[T, number]>;
    selected?: unknown;
    stride?: number;
    table?: boolean;
  } = $props();
  let start = $state(0);
  let count = $state(100);
  const windowed = $derived(rows.length > 150);
  const first = $derived(
    windowed ? Math.min(start, Math.max(0, rows.length - count)) : 0,
  );
  const visible = $derived(windowed ? rows.slice(first, first + count) : rows);

  function track(element: HTMLElement) {
    if (!windowed) return;
    const height = stride;
    function measure() {
      const top = element.getBoundingClientRect().top;
      start = Math.max(0, Math.floor(-top / height) - 20);
      count = Math.ceil(window.innerHeight / height) + 40;
    }
    measure();
    document.addEventListener("scroll", measure, true);
    const observer = new ResizeObserver(measure);
    observer.observe(element);
    // A sibling above the table can expand without scrolling or changing
    // the table's own dimensions.
    if (element.parentElement) observer.observe(element.parentElement);
    window.addEventListener("resize", measure);
    return () => {
      document.removeEventListener("scroll", measure, true);
      window.removeEventListener("resize", measure);
      observer.disconnect();
    };
  }

  function reveal(element: HTMLElement) {
    const id = selected;
    if (!id) return;
    const frame = requestAnimationFrame(() => {
      const index = rows.findIndex((row) => row.id === id);
      if (index < 0) return;
      const rect = element.getBoundingClientRect();
      for (
        let parent = element.parentElement;
        parent;
        parent = parent.parentElement
      ) {
        if (
          !/auto|scroll/.test(getComputedStyle(parent).overflowY) ||
          parent.scrollHeight <= parent.clientHeight
        )
          continue;
        const bounds = parent.getBoundingClientRect();
        const top = Math.max(0, bounds.top);
        const bottom = Math.min(window.innerHeight, bounds.bottom);
        if (rect.bottom <= top || rect.top >= bottom) return;
        const y = rect.top + index * stride;
        if (y < top) parent.scrollTop += y - top;
        else if (y + stride > bottom) parent.scrollTop += y + stride - bottom;
        break;
      }
    });
    return () => cancelAnimationFrame(frame);
  }
</script>

<div
  role={table ? "rowgroup" : "tree"}
  class="min-w-0 pt-(--before-rows) pb-(--after-rows)"
  style:--before-rows={`${first * stride}px`}
  style:--after-rows={`${(rows.length - first - visible.length) * stride}px`}
  {@attach track}
  {@attach reveal}
>
  {#each visible as row, index (row.id)}
    {@render children(row, first + index)}
  {/each}
</div>
