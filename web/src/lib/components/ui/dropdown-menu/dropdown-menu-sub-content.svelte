<script lang="ts">
  import { DropdownMenu as DropdownMenuPrimitive } from "bits-ui";
  import { cn, type WithoutChildrenOrChild } from "$lib/utils.js";
  import DropdownMenuPortal from "./dropdown-menu-portal.svelte";
  import type { ComponentProps } from "svelte";

  let {
    ref = $bindable(null),
    class: className,
    align = "start",
    alignOffset = -3,
    portalProps,
    ...restProps
  }: DropdownMenuPrimitive.SubContentProps & {
    portalProps?: WithoutChildrenOrChild<
      ComponentProps<typeof DropdownMenuPortal>
    >;
  } = $props();
</script>

<DropdownMenuPortal {...portalProps}>
  <DropdownMenuPrimitive.SubContent
    bind:ref
    data-slot="dropdown-menu-sub-content"
    {align}
    {alignOffset}
    class={cn(
      "data-open:animate-in data-closed:animate-out data-closed:fade-out-0 data-open:fade-in-0 data-closed:zoom-out-95 data-open:zoom-in-95 data-[side=bottom]:slide-in-from-top-2 data-[side=left]:slide-in-from-right-2 data-[side=right]:slide-in-from-left-2 data-[side=top]:slide-in-from-bottom-2 text-popover-foreground min-w-[96px] rounded-lg shadow-panel duration-100 z-50 origin-(--bits-dropdown-menu-content-transform-origin) overflow-hidden animate-none! relative p-1 bg-popover **:data-[slot$=-item]:focus:bg-hover **:data-[slot$=-item]:data-highlighted:bg-hover **:data-[slot$=-separator]:bg-border **:data-[slot$=-trigger]:focus:bg-hover **:data-[slot$=-trigger]:aria-expanded:bg-hover",
      className,
    )}
    {...restProps}
  />
</DropdownMenuPortal>
