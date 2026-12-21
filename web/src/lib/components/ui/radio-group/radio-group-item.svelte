<script lang="ts">
  import { RadioGroup as RadioGroupPrimitive } from "bits-ui";
  import { cn } from "$lib/utils.js";

  // An option that explains itself: a radio mark, a title and a description.
  // Pass the title as `aria-label` to keep the description out of the name.
  let {
    ref = $bindable(null),
    title,
    description,
    class: className,
    ...restProps
  }: Omit<RadioGroupPrimitive.ItemProps, "children"> & {
    title: string;
    description?: string;
  } = $props();
</script>

<RadioGroupPrimitive.Item
  bind:ref
  data-slot="radio-group-item"
  class={cn(
    "group/radio-item flex w-full items-start gap-2 rounded-md p-2 text-left text-body transition-colors outline-none hover:bg-hover focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-ring disabled:pointer-events-none disabled:opacity-50 data-[state=checked]:text-foreground max-sm:min-h-(--control-touch) any-pointer-coarse:min-h-(--control-touch)",
    className,
  )}
  {...restProps}
>
  <span
    aria-hidden="true"
    class="mt-0.5 flex size-4 shrink-0 items-center justify-center rounded-full border border-input group-data-[state=checked]/radio-item:border-primary"
  >
    <span
      class="size-2 rounded-full bg-primary opacity-0 group-data-[state=checked]/radio-item:opacity-100"
    ></span>
  </span>
  <span class="grid min-w-0 gap-0.5">
    <span class="text-sm font-medium">{title}</span>
    {#if description}<span class="text-xs text-muted-foreground"
        >{description}</span
      >{/if}
  </span>
</RadioGroupPrimitive.Item>
