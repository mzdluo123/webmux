<script lang="ts">
  import { NavigationMenu as NavigationMenuPrimitive } from "bits-ui";
  import { cn } from "$lib/utils.js";
  import { tv } from "tailwind-variants";

  const linkVariants = tv({
    base: "flex items-center gap-2 outline-none transition-colors focus-visible:ring-2 focus-visible:ring-ring/50 [&_svg:not([class*='size-'])]:size-4",
    variants: {
      variant: {
        default:
          "data-active:focus:bg-muted data-active:hover:bg-muted data-active:bg-muted/50 hover:bg-muted focus:bg-muted rounded-none p-2 text-xs",
        section:
          "relative min-h-(--control-default) rounded-none px-3 py-2 text-sm font-medium whitespace-nowrap text-muted-foreground hover:text-foreground data-active:text-foreground after:pointer-events-none after:absolute after:inset-x-2 after:bottom-0 after:h-0.5 after:rounded-full after:bg-foreground after:opacity-0 after:transition-opacity data-active:after:opacity-100 lg:w-full lg:rounded-sm lg:pl-3.5 lg:hover:bg-muted/50 lg:after:inset-y-1.5 lg:after:right-auto lg:after:left-0 lg:after:h-auto lg:after:w-0.5",
      },
    },
  });

  let {
    ref = $bindable(null),
    class: className,
    variant = "default",
    ...restProps
  }: NavigationMenuPrimitive.LinkProps & {
    variant?: "default" | "section";
  } = $props();
</script>

<NavigationMenuPrimitive.Link
  bind:ref
  data-slot="navigation-menu-link"
  class={cn(linkVariants({ variant }), className)}
  {...restProps}
/>
