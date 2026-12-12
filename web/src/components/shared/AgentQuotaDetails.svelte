<script lang="ts">
  import { onMount } from "svelte";
  import IconRefresh from "~icons/tabler/refresh";
  import { Button } from "$lib/components/ui/button";
  import {
    formatCompactTokens,
    formatResetCountdown,
    formatWindowLabel,
    isResetElapsed,
    LOW_QUOTA_PERCENT,
    quotaWindowTotalTokens,
  } from "../../domains/sessions/agent-quota";
  import type { AgentQuotas } from "../../hooks/settings/agent-quotas.svelte";
  import LaunchConfigIcon, {
    hasLaunchIcon,
  } from "../settings/LaunchConfigIcon.svelte";
  import { locale } from "$lib/locale";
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

  function formatTimestamp(iso: string | undefined): string {
    if (!iso) return "";
    const ms = Date.parse(iso);
    if (!Number.isFinite(ms)) return "";
    return new Date(ms).toLocaleString(locale.current, {
      month: "numeric",
      day: "numeric",
      hour: "2-digit",
      minute: "2-digit",
    });
  }
</script>

<section
  data-agent-quota-details
  aria-label={m.quota_section_title()}
  class="space-y-3 border-t pt-3 text-xs"
>
  <div class="flex items-center justify-between gap-2">
    <h3 class="font-medium text-foreground">{m.quota_section_title()}</h3>
    <Button
      variant="outline"
      size="xs"
      disabled={busy}
      onclick={() => void quotas.load(true)}
    >
      <IconRefresh
        class={["size-3.5 shrink-0", busy && "animate-spin"]}
        aria-hidden="true"
      />
      <span>{busy ? m.quota_refreshing() : m.quota_refresh_now()}</span>
    </Button>
  </div>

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
        <div
          class="space-y-2 border-t pt-2.5 first:border-t-0 first:pt-0"
          data-agent-quota-card={agent.id}
        >
          <div class="flex items-center justify-between gap-2">
            <span
              class="inline-flex min-w-0 items-center gap-1.5 font-medium text-foreground"
            >
              {#if hasLaunchIcon(agent.icon)}
                <LaunchConfigIcon icon={agent.icon} size="xs" />
              {/if}
              <span class="truncate">{agent.title}</span>
            </span>
            <span
              class="shrink-0 text-muted-foreground"
              title={agent.mode === "exact_quota"
                ? m.quota_mode_exact_desc()
                : m.quota_mode_local_desc()}
            >
              {agent.mode === "exact_quota"
                ? m.quota_mode_exact_tag()
                : m.quota_pill_local_tag()}
            </span>
          </div>

          <div class="space-y-2">
            {#each agent.windows as win (win.id)}
              {@const winLabel = formatWindowLabel(win.windowMinutes)}
              <div class="space-y-1">
                <div class="flex items-baseline justify-between gap-2">
                  <span class="font-medium text-muted-foreground"
                    >{winLabel}</span
                  >
                  {#if agent.mode === "exact_quota" && win.remainingPercent !== undefined && win.usedPercent !== undefined}
                    <span
                      class={[
                        "tabular-nums",
                        win.remainingPercent <= 0
                          ? "text-destructive"
                          : win.remainingPercent <= LOW_QUOTA_PERCENT
                            ? "text-warning"
                            : "text-foreground",
                      ]}
                    >
                      {m.quota_window_remaining({
                        remaining: String(Math.round(win.remainingPercent)),
                        used: String(Math.round(win.usedPercent)),
                      })}
                    </span>
                  {:else}
                    <span class="text-foreground tabular-nums">
                      {m.quota_window_tokens({
                        total: formatCompactTokens(quotaWindowTotalTokens(win)),
                        turns: String(win.turns ?? 0),
                        sessions: String(win.sessions ?? 0),
                      })}
                    </span>
                  {/if}
                </div>
                {#if agent.mode === "exact_quota" && win.remainingPercent !== undefined}
                  {@const winReset = formatResetCountdown(win.resetsAt, now)}
                  {@const winElapsed = isResetElapsed(win.resetsAt, now)}
                  <div class="h-1.5 w-full overflow-hidden rounded-sm bg-muted">
                    <div
                      class={[
                        "h-full w-(--quota-width) rounded-sm",
                        win.remainingPercent <= 0
                          ? "bg-destructive"
                          : win.remainingPercent <= LOW_QUOTA_PERCENT
                            ? "bg-warning"
                            : "bg-primary",
                      ]}
                      style:--quota-width={`${Math.max(0, Math.min(100, Math.round(win.remainingPercent)))}%`}
                    ></div>
                  </div>
                  {#if winReset}
                    <p class="text-muted-foreground tabular-nums">
                      {m.quota_window_resets_at({
                        countdown: winReset,
                        at: formatTimestamp(win.resetsAt),
                      })}
                    </p>
                  {:else if winElapsed}
                    <p class="text-muted-foreground">
                      {m.quota_window_reset_elapsed()}
                    </p>
                  {/if}
                {:else if (win.cacheReadTokens ?? 0) > 0}
                  <p class="text-muted-foreground tabular-nums">
                    {m.quota_window_cache_read({
                      tokens: formatCompactTokens(win.cacheReadTokens ?? 0),
                    })}
                  </p>
                {/if}
              </div>
            {/each}
          </div>

          {#if agent.truncated}
            <p class="text-warning">{m.quota_truncated_note()}</p>
          {/if}
          {#if agent.sampledAt}
            <p class="text-muted-foreground tabular-nums">
              {m.quota_sampled_at({
                at: formatTimestamp(agent.sampledAt),
              })}
            </p>
          {/if}
        </div>
      {/each}
    </div>
  {/if}
</section>
