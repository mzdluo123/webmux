<script lang="ts" module>
  import { type VariantProps, tv } from "tailwind-variants";

  // Clickable regions inside lists, tab strips and cards. Unlike Button they
  // take no control sizing, so virtualized rows keep their fixed height; use
  // Button for standalone controls.
  // A file-tree row without its end padding; the variants below add it.
  const fileTree =
    "relative flex min-h-7 w-full touch-manipulation items-center gap-1.5 rounded-sm py-1 pl-1.5 text-left text-xs outline-none select-none hover:bg-hover focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-ring aria-[current=page]:font-medium aria-[current=page]:text-foreground aria-[current=page]:before:absolute aria-[current=page]:before:inset-y-1 aria-[current=page]:before:left-0 aria-[current=page]:before:w-0.5 aria-[current=page]:before:rounded-full aria-[current=page]:before:bg-primary disabled:opacity-50 data-[drop-target=true]:bg-primary/10 data-[drop-target=true]:ring-1 data-[drop-target=true]:ring-inset data-[drop-target=true]:ring-primary max-sm:min-h-(--control-touch-compact) max-sm:text-sm any-pointer-coarse:min-h-(--control-touch-compact) [-webkit-touch-callout:none]";
  const navigation =
    "relative flex min-h-11 w-full min-w-0 items-center gap-2 rounded-md px-3 py-2.5 text-left text-sm font-medium text-body outline-none hover:bg-hover focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-ring aria-pressed:font-medium aria-pressed:text-foreground aria-pressed:before:absolute aria-pressed:before:inset-y-3 aria-pressed:before:left-0 aria-pressed:before:w-0.5 aria-pressed:before:rounded-full aria-pressed:before:bg-primary aria-[current=page]:font-medium aria-[current=page]:text-foreground aria-[current=page]:before:absolute aria-[current=page]:before:inset-y-3 aria-[current=page]:before:left-0 aria-[current=page]:before:w-0.5 aria-[current=page]:before:rounded-full aria-[current=page]:before:bg-primary";
  const compactRow =
    "relative flex min-h-7 w-full min-w-0 touch-manipulation items-center gap-1.5 rounded-sm py-1 pr-2 pl-2 text-left text-xs text-body outline-none select-none hover:bg-hover focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-ring aria-selected:font-medium aria-selected:text-foreground aria-selected:before:absolute aria-selected:before:inset-y-1 aria-selected:before:left-0 aria-selected:before:w-0.5 aria-selected:before:rounded-full aria-selected:before:bg-primary aria-[current=true]:font-medium aria-[current=true]:text-foreground aria-[current=true]:before:absolute aria-[current=true]:before:inset-y-1 aria-[current=true]:before:left-0 aria-[current=true]:before:w-0.5 aria-[current=true]:before:rounded-full aria-[current=true]:before:bg-primary data-[has-action=true]:pr-7 max-sm:min-h-(--control-touch-compact) max-sm:text-sm max-sm:data-[has-action=true]:pr-(--control-touch-compact) any-pointer-coarse:min-h-(--control-touch-compact) any-pointer-coarse:data-[has-action=true]:pr-(--control-touch-compact) [-webkit-touch-callout:none]";
  const listButtonVariants = tv({
    base: "",
    variants: {
      variant: {
        // Inherits the surrounding text, e.g. a breadcrumb segment.
        text: "",
        // A file or change in a navigation list.
        row: "relative gap-1.5 rounded-sm px-2 py-1 text-left text-xs outline-none hover:bg-hover focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-ring aria-pressed:font-medium aria-pressed:before:absolute aria-pressed:before:inset-y-1 aria-pressed:before:left-0 aria-pressed:before:w-0.5 aria-pressed:before:rounded-full aria-pressed:before:bg-primary",
        // aria-pressed marks a chosen filter, aria-current the page shown.
        navigation,
        // A navigation row with a file-tree-action button over its end
        // (sidebar chat rows). With a mouse the button appears over the
        // row's trailing mark on hover; touch screens keep room for the
        // always-shown button, and rows without one use it too so their
        // ends line up.
        "navigation-action": `${navigation} any-pointer-coarse:pr-(--control-touch)`,
        "navigation-compact-action": `${navigation} min-h-9 gap-2 px-2.5 py-1.5 leading-tight any-pointer-coarse:min-h-11 any-pointer-coarse:pr-(--control-touch) [&_[data-slot=sidebar-session-location]]:mt-0.5`,
        // Conversation ticks keep their height; the rail groups overflow.
        // AI reply counts use bounded lengths; labels carry the exact count.
        turn: "flex h-3 min-h-3 w-9 shrink-0 cursor-pointer items-center rounded-sm pl-1 outline-none focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-ring [&_span]:h-0.5 [&_span]:max-h-full [&_span]:w-3 [&_span]:origin-left [&_span]:rounded-full [&_span]:bg-muted-foreground [&_span]:opacity-40 [&_span]:transition-[transform,opacity,background-color] [&_span]:duration-150 [&_span]:ease-out hover:[&_span]:scale-x-110 hover:[&_span]:opacity-80 aria-[current=location]:[&_span]:opacity-100 data-[turn-role=user]:[&_span]:bg-foreground data-[turn-role=agent]:[&_span]:bg-info data-[turn-volume=few]:[&_span]:w-4 data-[turn-volume=several]:[&_span]:w-5 data-[turn-volume=many]:[&_span]:w-6 motion-reduce:[&_span]:transition-none",
        // Tree rows follow the code panel's compact touch target on touch
        // screens and narrow windows; a long press must not select text or
        // raise the iOS link callout. data-drop-target marks the folder that
        // receives files dragged over the tree.
        "file-tree": `${fileTree} pr-7 max-sm:pr-(--control-touch-compact) any-pointer-coarse:pr-(--control-touch-compact)`,
        // A file-tree row whose action button appears over its end on
        // hover with a mouse (the sidebar tree), so its trailing mark sits
        // at the edge; touch screens keep room for the always-shown button.
        "file-tree-overlay": `${fileTree} pr-1.5 any-pointer-coarse:pr-(--control-touch-compact)`,
        "file-tree-root":
          "relative flex min-h-8 w-full touch-manipulation items-center gap-1.5 rounded-sm py-1 pr-7 pl-1.5 text-left text-xs font-semibold text-body outline-none select-none hover:bg-hover focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-ring data-[drop-target=true]:bg-primary/10 data-[drop-target=true]:ring-1 data-[drop-target=true]:ring-inset data-[drop-target=true]:ring-primary max-sm:min-h-(--control-touch-compact) max-sm:pr-(--control-touch-compact) max-sm:text-sm any-pointer-coarse:min-h-(--control-touch-compact) any-pointer-coarse:pr-(--control-touch-compact) [-webkit-touch-callout:none]",
        // Inline, always visible review toggle; state changes the icon tone only.
        "review-toggle":
          "flex size-8 shrink-0 items-center justify-center rounded-sm text-body outline-none hover:bg-hover hover:text-foreground focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-ring aria-pressed:text-primary max-sm:size-(--control-touch-compact) any-pointer-coarse:size-(--control-touch-compact) [&_svg]:size-4",
        // The actions button over the end of a file-tree row: shown while
        // its row is hovered or focused or its menu is open, always on
        // touch screens. Inset by 1px so its hover fill leaves the row's
        // current/focus ring visible.
        "file-tree-action":
          "absolute inset-y-px right-px flex w-7 items-center justify-center rounded-sm text-body opacity-0 outline-none group-focus-within/row:opacity-100 group-hover/row:opacity-100 hover:bg-hover hover:text-foreground focus-visible:opacity-100 focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-ring aria-expanded:bg-hover aria-expanded:opacity-100 max-sm:w-(--control-touch-compact) any-pointer-coarse:w-(--control-touch-compact) any-pointer-coarse:opacity-100 [&_svg]:size-4",
        // One action of a bottom action sheet; data-destructive marks
        // actions that discard data.
        "action-sheet":
          "flex min-h-(--control-touch) w-full items-center gap-3 rounded-md px-3 text-left text-base outline-none hover:bg-hover focus-visible:ring-1 focus-visible:ring-ring disabled:opacity-50 data-[destructive=true]:text-destructive [&_svg]:size-5 [&_svg]:shrink-0",
        // The body of a list item whose actions sit beside it.
        content:
          "gap-1 text-left outline-none focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-ring",
        // A multiline choice with room for a label and supporting text.
        option: `${compactRow} min-h-(--control-default) gap-2 rounded-md py-2 text-sm disabled:opacity-50 max-sm:min-h-(--control-touch) any-pointer-coarse:min-h-(--control-touch)`,
        // A suggestion under an input; aria-selected marks the highlighted one.
        suggestion:
          "gap-2 rounded-sm px-2 py-1.5 text-left text-xs hover:bg-hover aria-selected:bg-hover",
        // A document tab and its close button.
        tab: "relative px-2 py-1.5 text-xs whitespace-nowrap outline-none focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-ring aria-selected:font-medium aria-selected:text-foreground aria-[current=true]:font-medium aria-[current=true]:text-foreground aria-[current=true]:after:absolute aria-[current=true]:after:inset-x-2 aria-[current=true]:after:bottom-0 aria-[current=true]:after:h-0.5 aria-[current=true]:after:bg-foreground",
        "tab-close": "px-2",
        // Inline-flowing link and monospace code-location link inside rows.
        link: "rounded-sm text-left break-all text-primary underline underline-offset-2 outline-none hover:opacity-80 focus-visible:ring-1 focus-visible:ring-ring",
        "code-link":
          "rounded-sm text-left font-mono text-xs break-all text-primary underline underline-offset-2 outline-none hover:opacity-80 focus-visible:ring-1 focus-visible:ring-ring",
        // Compact selectable rows and trailing action buttons inside the Git workbench.
        "compact-row": `${compactRow} disabled:pointer-events-none disabled:opacity-50`,
        "section-header":
          "flex min-h-7 w-full touch-manipulation items-center gap-1 rounded-sm px-1.5 py-1 text-left text-xs font-semibold text-body outline-none select-none hover:bg-hover hover:text-foreground focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-ring max-sm:min-h-(--control-touch-compact)",
        // Compact gutter provenance button beside each blame source line.
        "provenance-gutter":
          "flex w-36 shrink-0 items-center gap-1.5 border-r border-border px-2 py-0.5 text-left font-mono text-xs text-body outline-none select-none hover:text-foreground focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-ring sm:w-52",
        // Selectable changed diff line inside sub-hunk line staging.
        "diff-line":
          "flex min-w-0 flex-1 cursor-pointer items-start gap-2 text-left font-mono text-xs outline-none focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-ring disabled:cursor-not-allowed disabled:opacity-50",
      },
    },
    defaultVariants: {
      variant: "text",
    },
  });

  type ListButtonVariant = VariantProps<typeof listButtonVariants>["variant"];
</script>

<script lang="ts">
  import { cn, type WithElementRef } from "$lib/utils.js";
  import type {
    HTMLAnchorAttributes,
    HTMLButtonAttributes,
  } from "svelte/elements";

  let {
    ref = $bindable(null),
    class: className,
    variant = "text",
    href = undefined,
    type = "button",
    children,
    ...restProps
  }: WithElementRef<HTMLButtonAttributes> &
    WithElementRef<HTMLAnchorAttributes> & {
      variant?: ListButtonVariant;
    } = $props();
</script>

{#if href}
  <a
    bind:this={ref}
    data-slot="list-button"
    class={cn(listButtonVariants({ variant }), className)}
    {href}
    {...restProps}
  >
    {@render children?.()}
  </a>
{:else}
  <button
    bind:this={ref}
    data-slot="list-button"
    class={cn(listButtonVariants({ variant }), className)}
    {type}
    {...restProps}
  >
    {@render children?.()}
  </button>
{/if}
