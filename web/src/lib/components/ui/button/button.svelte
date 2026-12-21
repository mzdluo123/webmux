<script lang="ts" module>
  import { type VariantProps, tv } from "tailwind-variants";
  import { cn, type WithElementRef } from "$lib/utils.js";
  import type {
    HTMLAnchorAttributes,
    HTMLButtonAttributes,
  } from "svelte/elements";

  // Persistent selection is independent of transient pointer feedback.
  const active =
    "aria-expanded:border-foreground/50 aria-expanded:text-foreground aria-pressed:border-foreground/50 aria-pressed:text-foreground aria-[current=true]:border-foreground/50 aria-[current=true]:text-foreground";
  const subtle = "hover:bg-accent hover:text-foreground active:bg-border";
  const primary =
    "bg-primary text-primary-foreground hover:bg-primary-hover active:bg-primary-pressed";
  const danger =
    "text-destructive hover:bg-destructive-soft active:bg-destructive/15 focus-visible:ring-destructive";

  export const buttonVariants = tv({
    base: "wm-control group/button inline-flex shrink-0 items-center justify-center rounded-md border border-transparent bg-clip-padding text-sm font-medium whitespace-nowrap transition-colors outline-none select-none focus-visible:ring-1 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-background aria-invalid:border-destructive disabled:pointer-events-none disabled:border-transparent disabled:bg-muted disabled:text-muted-foreground aria-disabled:pointer-events-none aria-disabled:border-transparent aria-disabled:bg-muted aria-disabled:text-muted-foreground [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4",
    variants: {
      variant: {
        default: primary,
        outline: `border-input bg-background hover:bg-rail active:bg-accent ${active}`,
        ghost: `text-body ${subtle} ${active}`,
        // The group draws the moving selection line for these buttons.
        mode: `text-muted-foreground aria-pressed:text-foreground ${subtle}`,
        destructive: `border-destructive ${danger}`,
        "destructive-outline": `border-destructive/50 ${danger}`,
        success: primary,
        link: "text-primary underline-offset-4 hover:underline",
        quiet: `text-muted-foreground ${subtle} ${active}`,
      },
      size: {
        default:
          "h-(--control-default) gap-2 px-3 has-data-[icon=inline-end]:pr-2 has-data-[icon=inline-start]:pl-2",
        xs: "h-(--control-xs) gap-1 rounded-md px-2 text-xs has-data-[icon=inline-end]:pr-1.5 has-data-[icon=inline-start]:pl-1.5 [&_svg:not([class*='size-'])]:size-3",
        sm: "h-(--control-sm) gap-1.5 rounded-md px-2.5 text-xs has-data-[icon=inline-end]:pr-1.5 has-data-[icon=inline-start]:pl-1.5 [&_svg:not([class*='size-'])]:size-3.5",
        lg: "h-(--control-lg) gap-2 px-4 has-data-[icon=inline-end]:pr-2 has-data-[icon=inline-start]:pl-2",
        icon: "size-(--control-default)",
        "icon-xs":
          "size-(--control-xs) rounded-md [&_svg:not([class*='size-'])]:size-3",
        "icon-sm": "size-(--control-sm) rounded-md",
        "icon-lg": "size-(--control-lg)",
        // Narrow layouts: the touch size below `sm`, the regular size above.
        "icon-touch": "size-(--control-touch) sm:size-(--control-default)",
        // Compact toolbars that keep a full touch target on phones only.
        "icon-touch-sm": "size-(--control-touch) sm:size-(--control-sm)",
        "sm-touch":
          "h-(--control-touch) sm:h-(--control-default) gap-1.5 rounded-md px-4 text-xs has-data-[icon=inline-end]:pr-1.5 has-data-[icon=inline-start]:pl-1.5 [&_svg:not([class*='size-'])]:size-3.5",
      },
      // Floats above content, e.g. an overlay action on a terminal or code.
      raised: {
        true: "border-border bg-popover shadow-panel",
      },
      // A long text label that wraps instead of overflowing a narrow row
      // (large text on a phone); it keeps its height until it has to wrap.
      wrap: {
        true: "h-auto min-h-(--control-default) max-w-full py-1.5 text-center whitespace-normal",
      },
    },
    defaultVariants: {
      variant: "default",
      size: "default",
    },
  });

  export type ButtonVariant = VariantProps<typeof buttonVariants>["variant"];
  export type ButtonSize = VariantProps<typeof buttonVariants>["size"];

  export type ButtonProps = WithElementRef<HTMLButtonAttributes> &
    WithElementRef<HTMLAnchorAttributes> & {
      variant?: ButtonVariant;
      size?: ButtonSize;
      raised?: boolean;
      wrap?: boolean;
    };
</script>

<script lang="ts">
  let {
    class: className,
    variant = "default",
    size = "default",
    raised = false,
    wrap = false,
    ref = $bindable(null),
    href = undefined,
    type = "button",
    disabled,
    children,
    ...restProps
  }: ButtonProps = $props();
</script>

{#if href}
  <a
    bind:this={ref}
    data-slot="button"
    class={cn(buttonVariants({ variant, size, raised, wrap }), className)}
    href={disabled ? undefined : href}
    aria-disabled={disabled}
    role={disabled ? "link" : undefined}
    tabindex={disabled ? -1 : undefined}
    {...restProps}
  >
    {@render children?.()}
  </a>
{:else}
  <button
    bind:this={ref}
    data-slot="button"
    class={cn(buttonVariants({ variant, size, raised, wrap }), className)}
    {type}
    {disabled}
    {...restProps}
  >
    {@render children?.()}
  </button>
{/if}
