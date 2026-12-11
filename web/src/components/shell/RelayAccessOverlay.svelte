<script lang="ts">
  import {
    relayAuth,
    relayGate,
    relayReconnecting,
  } from "../../platform/relay-auth.svelte";
  import LazyModule from "../shared/LazyModule.svelte";
  import RelayReconnectIndicator from "./RelayReconnectIndicator.svelte";

  const loadRelayAuthGate = () => import("./RelayAuthGate.svelte");

  let {
    checking,
    returnTo,
    hasShell,
    onretry,
  }: {
    checking: boolean;
    returnTo: string;
    /** The shell mounts its own indicator beside the sidebar. */
    hasShell: boolean;
    onretry: () => void;
  } = $props();
</script>

{#if relayGate()}
  <div class="fixed inset-0 z-[100] overflow-y-auto bg-background">
    <LazyModule load={loadRelayAuthGate}>
      {#snippet children(page)}<page.default
          reason={relayAuth.reason === "reconnecting"
            ? undefined
            : relayAuth.reason}
          {returnTo}
        />{/snippet}
    </LazyModule>
  </div>
{:else if relayReconnecting() && !hasShell}
  <RelayReconnectIndicator {checking} {returnTo} {onretry} />
{/if}
