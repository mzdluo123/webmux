<script lang="ts">
  import { onMount } from "svelte";
  import { Button } from "$lib/components/ui/button";
  import type { AgentQuotas } from "../../hooks/settings/agent-quotas.svelte";
  import AgentQuotaCard from "./AgentQuotaCard.svelte";
  import AgentQuotaSection from "./AgentQuotaSection.svelte";
  import { m } from "$lib/paraglide/messages.js";

  let { quotas }: { quotas: AgentQuotas } = $props();

  let now = $state(Date.now());
  onMount(() => {
    const timer = setInterval(() => {
      now = Date.now();
    }, 30_000);
    return () => clearInterval(timer);
  });

  const availableAgents = $derived(
    (quotas.report?.agents ?? []).filter(
      (agent) => agent.status === "available" && agent.windows.length > 0,
    ),
  );
  const busy = $derived(quotas.loading || quotas.refreshing);
</script>

<AgentQuotaSection {busy} onrefresh={() => void quotas.load(true)}>
  {#if quotas.loading && !quotas.report}
    <p class="text-muted-foreground">{m.quota_loading()}</p>
  {:else if quotas.error && availableAgents.length === 0}
    <div class="flex items-center justify-between gap-2">
      <p class="text-muted-foreground">{m.quota_load_failed()}</p>
      <Button
        variant="outline"
        size="xs"
        disabled={busy}
        onclick={() => void quotas.load(true)}
      >
        <span>{m.quota_retry()}</span>
      </Button>
    </div>
  {:else if availableAgents.length === 0}
    <p class="text-muted-foreground">{m.quota_empty()}</p>
  {:else}
    <div class="space-y-3">
      {#each availableAgents as agent (agent.id)}
        <AgentQuotaCard {agent} {now} />
      {/each}
    </div>
  {/if}
</AgentQuotaSection>
