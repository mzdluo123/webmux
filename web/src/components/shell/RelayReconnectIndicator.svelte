<script lang="ts">
  import * as Popover from "$lib/components/ui/popover";
  import { Button } from "$lib/components/ui/button";
  import { cn } from "$lib/utils";
  import { m } from "$lib/paraglide/messages.js";
  import RelayReconnectDetails from "./RelayReconnectDetails.svelte";
  import { useBottomDockLift } from "../../hooks/shared/bottom-dock.svelte";

  let {
    checking = false,
    returnTo,
    onretry,
    class: className,
  }: {
    checking?: boolean;
    returnTo: string;
    onretry: () => void;
    class?: string;
  } = $props();

  const statusLabel = $derived(
    checking ? m.s1_disconnected_reconnecting() : m.relay_reconnect_paused(),
  );

  const lift = useBottomDockLift(() => true);
</script>

<div
  class={cn(
    "fixed bottom-[calc(var(--reconnect-lift,0px)+0.5rem)] z-50",
    className ?? "left-2",
  )}
  data-reconnect-indicator
  style:--reconnect-lift={`${lift()}px`}
>
  <Popover.Root>
    <Popover.Trigger>
      {#snippet child({ props })}
        <Button
          {...props}
          variant="outline"
          size="sm"
          raised
          aria-label={m.relay_reconnect_status_aria({ status: statusLabel })}
          title={statusLabel}
        >
          <span
            aria-hidden="true"
            class="status-dot status-waiting shrink-0"
            class:motion-safe:animate-pulse={checking}
          ></span>
          <span class="truncate text-warning">{statusLabel}</span>
        </Button>
      {/snippet}
    </Popover.Trigger>
    <Popover.Content
      side="top"
      align="start"
      role="dialog"
      aria-label={m.s1_host_status()}
      class="w-[min(20rem,calc(100vw-2rem))] gap-3"
    >
      <RelayReconnectDetails {checking} {returnTo} {onretry} />
    </Popover.Content>
  </Popover.Root>
</div>
