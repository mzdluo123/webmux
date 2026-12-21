<script lang="ts">
  import { RadioGroup as RadioGroupPrimitive } from "bits-ui";
  import { cn } from "$lib/utils.js";

  let {
    ref = $bindable(null),
    class: className,
    ...restProps
  }: RadioGroupPrimitive.ItemProps = $props();
</script>

<RadioGroupPrimitive.Item
  bind:ref
  data-slot="segmented-control-item"
  class={cn(
    "relative inline-flex h-[calc(100%_-_1px)] flex-1 items-center justify-center gap-1.5 rounded-sm border border-transparent px-1.5 py-0.5 text-xs font-medium whitespace-nowrap text-body transition-colors hover:text-foreground focus-visible:border-ring focus-visible:ring-1 focus-visible:ring-ring focus-visible:outline-none disabled:pointer-events-none disabled:opacity-50 data-[state=checked]:font-medium data-[state=checked]:text-foreground [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4",
    "after:absolute after:inset-x-0 after:bottom-0 after:h-0.5 after:rounded-full after:bg-foreground after:opacity-0 after:transition-opacity data-[state=checked]:after:opacity-100 group-data-[size=header]/segmented-control:after:hidden",
    "group-data-wrap/segmented-control:flex-none",
    "group-data-[size=form]/segmented-control:h-auto group-data-[size=form]/segmented-control:min-h-(--control-xs) group-data-[size=form]/segmented-control:max-w-full group-data-[size=form]/segmented-control:flex-auto group-data-[size=form]/segmented-control:rounded-md group-data-[size=form]/segmented-control:px-2 group-data-[size=form]/segmented-control:text-sm group-data-[size=form]/segmented-control:font-normal group-data-[size=form]/segmented-control:whitespace-normal group-data-[size=form]/segmented-control:after:hidden",
    "group-data-[size=form]/segmented-control:data-[state=checked]:border-border group-data-[size=form]/segmented-control:data-[state=checked]:bg-card group-data-[size=form]/segmented-control:data-[state=checked]:[&_svg]:text-primary group-data-[size=form]/segmented-control:data-[state=unchecked]:hover:bg-card/60",
    "max-sm:group-data-[size=form]/segmented-control:min-h-(--control-touch-compact) any-pointer-coarse:group-data-[size=form]/segmented-control:min-h-(--control-touch-compact)",
    "group-data-[size=navigation]/segmented-control:h-auto group-data-[size=navigation]/segmented-control:min-w-0 group-data-[size=navigation]/segmented-control:py-1 group-data-[size=navigation]/segmented-control:text-center group-data-[size=navigation]/segmented-control:whitespace-normal",
    "group-data-[size=header]/segmented-control:z-10 group-data-[size=header]/segmented-control:h-[max(36px,1.25rem)] group-data-[size=header]/segmented-control:min-w-[44px] group-data-[size=header]/segmented-control:p-0 group-data-[size=header]/segmented-control:focus-visible:z-20 max-sm:group-data-[size=header]/segmented-control:h-[max(var(--control-touch),36px,1.25rem)] any-pointer-coarse:group-data-[size=header]/segmented-control:h-[max(var(--control-touch),36px,1.25rem)]",
    className,
  )}
  {...restProps}
/>
