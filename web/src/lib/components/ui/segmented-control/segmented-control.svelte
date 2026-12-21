<script lang="ts" module>
  import { tv, type VariantProps } from "tailwind-variants";

  // Form choices share a track. Navigation keeps the line-tab treatment.
  const segmentedControlVariants = tv({
    base: "group/segmented-control inline-flex w-fit items-center justify-center gap-2 p-0 text-body",
    variants: {
      size: {
        header:
          "relative isolate inline-grid w-max max-w-full shrink-0 auto-cols-fr grid-flow-col items-stretch gap-0 p-0",
        default: "h-8",
        form: "max-w-full items-stretch gap-1 rounded-lg bg-layer p-1",
        navigation:
          "min-h-8 w-full items-stretch max-sm:min-h-[calc(var(--control-touch)+8px)] any-pointer-coarse:min-h-[calc(var(--control-touch)+8px)]",
      },
      wrap: { true: "h-auto max-w-full flex-wrap justify-start" },
    },
    defaultVariants: { size: "default" },
  });
</script>

<script lang="ts">
  import { RadioGroup as RadioGroupPrimitive } from "bits-ui";
  import { cn } from "$lib/utils.js";

  let {
    ref = $bindable(null),
    value = $bindable(""),
    size = "default",
    wrap = false,
    class: className,
    ...restProps
  }: Omit<RadioGroupPrimitive.RootProps, "orientation"> & {
    size?: VariantProps<typeof segmentedControlVariants>["size"];
    wrap?: boolean;
  } = $props();
</script>

<RadioGroupPrimitive.Root
  bind:ref
  bind:value
  orientation="horizontal"
  data-slot="segmented-control"
  data-size={size}
  data-wrap={wrap || undefined}
  class={cn(segmentedControlVariants({ size, wrap }), className)}
  {...restProps}
/>
