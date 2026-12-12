<script lang="ts">
  import AgentQuotaDetails from "../../src/components/shared/AgentQuotaDetails.svelte";
  import type { AgentQuotaReport } from "../../src/contracts/schemas";
  import type { AgentQuotas } from "../../src/hooks/settings/agent-quotas.svelte";

  let {
    report = null,
    loading = false,
    refreshing = false,
    error = "",
    onrefresh = () => {},
  }: {
    report?: AgentQuotaReport | null;
    loading?: boolean;
    refreshing?: boolean;
    error?: string;
    onrefresh?: (refresh?: boolean) => void;
  } = $props();

  const quotas: AgentQuotas = {
    get report() {
      return report;
    },
    get loading() {
      return loading;
    },
    get refreshing() {
      return refreshing;
    },
    get error() {
      return error;
    },
    async load(refresh) {
      onrefresh(refresh);
    },
    dispose() {},
  };
</script>

<div class="w-80 p-3">
  <AgentQuotaDetails {quotas} />
</div>
