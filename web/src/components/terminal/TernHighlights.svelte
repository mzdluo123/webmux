<script lang="ts">
  let {
    boxes,
    active,
  }: {
    boxes: { id: string; x: number; y: number; w: number; h: number }[];
    active: string | undefined;
  } = $props();
</script>

<div
  data-tern-doc="hls"
  class="pointer-events-none absolute inset-0"
  aria-hidden="true"
>
  {#each boxes as box (box)}
    <div
      class="sf-doc-hl absolute"
      class:active={box.id === active}
      style:--x={`${box.x}px`}
      style:--y={`${box.y}px`}
      style:--w={`${box.w}px`}
      style:--h={`${box.h}px`}
    ></div>
  {/each}
</div>

<style>
  .sf-doc-hl {
    left: var(--x);
    top: var(--y);
    width: var(--w);
    height: var(--h);
    background: color-mix(in srgb, var(--warning) 20%, transparent);
  }
  .sf-doc-hl.active {
    background: color-mix(in srgb, var(--warning) 38%, transparent);
  }
</style>
