<script lang="ts">
  import type { Snippet } from "svelte";
  import IconInfoCircle from "~icons/tabler/info-circle";
  import { Button } from "$lib/components/ui/button";
  import * as Popover from "$lib/components/ui/popover";
  import { m } from "$lib/paraglide/messages.js";

  // "ⓘ" beside a one-line summary: the longer explanation opens on demand
  // instead of taking the first screen of a small phone.
  let {
    label = "",
    ariaLabel,
    dialogLabel,
    openOnHover = false,
    children,
  }: {
    /** What the hint explains; it names the button when `ariaLabel` is omitted. */
    label?: string;
    /** Explicit accessible name for the trigger button. */
    ariaLabel?: string;
    /** Accessible name for the popover dialog when exposed with `role="dialog"`. */
    dialogLabel?: string;
    /** Open on pointer hover while keeping keyboard focus on the trigger. */
    openOnHover?: boolean;
    children: Snippet;
  } = $props();
</script>

<Popover.Root>
  <Popover.Trigger
    {openOnHover}
    openDelay={openOnHover ? 100 : undefined}
    closeDelay={openOnHover ? 150 : undefined}
  >
    {#snippet child({ props })}
      <Button
        {...props}
        variant="quiet"
        size="icon-xs"
        aria-label={ariaLabel ?? m.s1_info_hint_aria({ label })}
        title={ariaLabel ?? m.s1_info_hint_title()}
        ><IconInfoCircle aria-hidden="true" /></Button
      >
    {/snippet}
  </Popover.Trigger>
  <Popover.Content
    role={dialogLabel ? "dialog" : undefined}
    aria-label={dialogLabel}
    align="start"
    collisionPadding={16}
    class="w-[min(20rem,calc(100vw-2rem))]"
    trapFocus={openOnHover ? false : undefined}
    onOpenAutoFocus={openOnHover
      ? (event) => event.preventDefault()
      : undefined}
    onCloseAutoFocus={openOnHover
      ? (event) => event.preventDefault()
      : undefined}
  >
    <div class="text-sm text-muted-foreground">{@render children()}</div>
  </Popover.Content>
</Popover.Root>
