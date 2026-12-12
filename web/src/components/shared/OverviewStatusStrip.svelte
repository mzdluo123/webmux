<script lang="ts">
  import { onMount, untrack } from "svelte";
  import IconActivity from "~icons/tabler/activity";
  import IconRefresh from "~icons/tabler/refresh";
  import { Button } from "$lib/components/ui/button";
  import * as Popover from "$lib/components/ui/popover";
  import {
    formatCompactTokens,
    formatResetCountdown,
    formatWindowLabel,
    isResetElapsed,
    LOW_QUOTA_PERCENT,
    primaryQuotaWindow,
    quotaWindowTotalTokens,
  } from "../../domains/sessions/agent-quota";
  import {
    BUSY_LOAD_RATIO,
    formatBytes,
    hostStrain,
  } from "../../domains/sessions/host-health";
  import { getShell } from "../../hooks/shared/shell.svelte";
  import type { AgentQuotaEntry } from "../../contracts/schemas";
  import LaunchConfigIcon, {
    hasLaunchIcon,
  } from "../settings/LaunchConfigIcon.svelte";
  import HostStatusDetails from "./HostStatusDetails.svelte";
  import { locale } from "$lib/locale";
  import { m } from "$lib/paraglide/messages.js";

  let { inset = false }: { inset?: boolean } = $props();

  const shell = getShell();
  const connection = $derived(shell.sessions.connection);
  const hostname = $derived(shell.setup.value.hostname);
  const health = $derived(shell.hostHealth.health);
  const latency = $derived(shell.hostHealth.latency);
  const measuring = $derived(shell.hostHealth.measuring);
  const agentQuotas = $derived(shell.agentQuotas);

  const p2p = $derived(shell.hostHealth.p2p);
  const effectiveLatency = $derived(
    p2p.mode === "p2p" && p2p.p2pRttMs !== null ? p2p.p2pRttMs : latency,
  );
  const strain = $derived(
    connection === "connected" ? hostStrain(effectiveLatency, health) : "",
  );

  let now = $state(Date.now());
  onMount(() => {
    const timer = setInterval(() => {
      now = Date.now();
    }, 30_000);
    return () => clearInterval(timer);
  });

  $effect(() => {
    const quotas = agentQuotas;
    if (!quotas) return;
    return untrack(() => quotas.mountOverview());
  });

  $effect(() => {
    const quotas = agentQuotas;
    if (!quotas || connection !== "connected") return;
    untrack(() => {
      if (!quotas.report && !quotas.loading && !quotas.refreshing) {
        void quotas.load(false);
      }
    });
  });

  const hostSummaryParts = $derived.by(() => {
    const parts: string[] = [];
    if (health?.load) {
      parts.push(
        m.overview_host_load_short({ load: health.load.one.toFixed(1) }),
      );
    }
    if (health?.memory) {
      parts.push(
        m.overview_host_mem_short({
          available: formatBytes(health.memory.available),
        }),
      );
    }
    return parts;
  });

  const availableAgents = $derived(
    (agentQuotas?.report?.agents ?? []).filter(
      (agent) => agent.status === "available" && agent.windows.length > 0,
    ),
  );
  const showQuotaError = $derived(
    Boolean(
      agentQuotas &&
      agentQuotas.error &&
      !agentQuotas.loading &&
      availableAgents.length === 0,
    ),
  );
  const visible = $derived(
    hostSummaryParts.length > 0 || availableAgents.length > 0 || showQuotaError,
  );

  function pillAriaLabel(agent: AgentQuotaEntry): string {
    const first = primaryQuotaWindow(agent);
    if (!first) return m.quota_pill_unavailable({ title: agent.title });
    if (agent.mode === "exact_quota" && first.remainingPercent !== undefined) {
      const rem = String(Math.round(first.remainingPercent));
      const reset = formatResetCountdown(first.resetsAt, now);
      return reset
        ? m.quota_pill_exact_reset({
            title: agent.title,
            remaining: rem,
            reset,
          })
        : m.quota_pill_exact_label({ title: agent.title, remaining: rem });
    }
    return m.quota_pill_local_label({
      title: agent.title,
      window: formatWindowLabel(first.windowMinutes),
      tokens: formatCompactTokens(quotaWindowTotalTokens(first)),
    });
  }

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
  data-overview-status-strip
  aria-label={visible ? m.overview_status_strip_label() : undefined}
  aria-hidden={visible ? undefined : "true"}
  class={[
    "flex min-h-(--control-xs) min-w-0 flex-wrap items-center gap-1.5",
    inset
      ? [
          "box-content shrink-0 border-b px-4 py-1.5 sm:px-6",
          visible ? "border-border" : "border-transparent",
        ]
      : "mb-3",
  ]}
>
  {#if visible}
    {#if hostSummaryParts.length > 0}
      {@const summary = hostSummaryParts.join(" · ")}
      {@const loadBusy = Boolean(
        health?.load && health.load.one > health.load.cpus * BUSY_LOAD_RATIO,
      )}
      <Popover.Root
        onOpenChange={(open) => {
          if (open) void shell.hostHealth.measure();
        }}
      >
        <Popover.Trigger>
          {#snippet child({ props })}
            <Button
              {...props}
              variant="outline"
              size="xs"
              class="max-w-full min-w-0"
              aria-label={m.overview_host_summary_label({ summary })}
              title={m.overview_host_summary_label({ summary })}
            >
              <IconActivity
                class={[
                  "size-3.5 shrink-0",
                  strain || loadBusy ? "text-warning" : "text-muted-foreground",
                ]}
                aria-hidden="true"
              />
              <span
                class={[
                  "truncate tabular-nums",
                  strain || loadBusy ? "text-warning" : "text-foreground",
                ]}>{summary}</span
              >
            </Button>
          {/snippet}
        </Popover.Trigger>
        <Popover.Content
          align="start"
          side="bottom"
          collisionPadding={16}
          role="dialog"
          aria-label={m.overview_host_details_label()}
          class="@container/host-status max-h-(--bits-popover-content-available-height) w-[min(18rem,calc(100vw-2rem))] gap-3 overflow-y-auto"
        >
          <HostStatusDetails
            {connection}
            {hostname}
            {health}
            {latency}
            {measuring}
            {p2p}
          />
        </Popover.Content>
      </Popover.Root>
    {/if}

    {#each availableAgents as agent (agent.id)}
      {@const first = primaryQuotaWindow(agent)}
      {@const rem = first?.remainingPercent}
      {@const reset = formatResetCountdown(first?.resetsAt, now)}
      {@const elapsed = isResetElapsed(first?.resetsAt, now)}
      {@const label = pillAriaLabel(agent)}
      <Popover.Root>
        <Popover.Trigger>
          {#snippet child({ props })}
            <Button
              {...props}
              variant="outline"
              size="xs"
              class="max-w-full min-w-0"
              aria-label={label}
              title={label}
            >
              {#if hasLaunchIcon(agent.icon)}
                <LaunchConfigIcon icon={agent.icon} size="xs" />
              {/if}
              {#if agent.mode === "exact_quota" && rem !== undefined}
                <span
                  class={[
                    "font-medium tabular-nums",
                    rem <= 0
                      ? "text-destructive"
                      : rem <= LOW_QUOTA_PERCENT
                        ? "text-warning"
                        : "text-foreground",
                  ]}>{Math.round(rem)}%</span
                >
                {#if reset}
                  <span class="text-muted-foreground tabular-nums">{reset}</span
                  >
                {:else if elapsed}
                  <span class="text-muted-foreground"
                    >{m.quota_pill_reset_pending()}</span
                  >
                {/if}
              {:else if first}
                <span class="tabular-nums text-foreground"
                  >{`${formatWindowLabel(first.windowMinutes)} ${formatCompactTokens(quotaWindowTotalTokens(first))}`}</span
                >
                <span class="text-muted-foreground max-sm:hidden"
                  >{m.quota_pill_local_tag()}</span
                >
              {/if}
            </Button>
          {/snippet}
        </Popover.Trigger>
        <Popover.Content
          align="start"
          side="bottom"
          collisionPadding={16}
          role="dialog"
          aria-label={m.quota_dialog_title({ title: agent.title })}
          class="max-h-(--bits-popover-content-available-height) w-[min(20rem,calc(100vw-2rem))] gap-3 overflow-y-auto"
        >
          <Popover.Header>
            <Popover.Title>
              <span class="inline-flex items-center gap-1.5">
                {#if hasLaunchIcon(agent.icon)}
                  <LaunchConfigIcon icon={agent.icon} size="xs" />
                {/if}
                <span>{m.quota_dialog_title({ title: agent.title })}</span>
              </span>
            </Popover.Title>
            <Popover.Description>
              {agent.mode === "exact_quota"
                ? m.quota_mode_exact_desc()
                : m.quota_mode_local_desc()}
            </Popover.Description>
          </Popover.Header>
          <div class="space-y-2.5 text-xs">
            {#each agent.windows as win (win.id)}
              {@const winLabel = formatWindowLabel(win.windowMinutes)}
              <div class="space-y-1 border-t pt-2 first:border-t-0 first:pt-0">
                <div class="flex items-baseline justify-between gap-2">
                  <span class="font-medium text-foreground">{winLabel}</span>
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
                    <span class="tabular-nums text-foreground">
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
            {#if agent.truncated}
              <p class="text-warning">{m.quota_truncated_note()}</p>
            {/if}
            <div class="flex items-center justify-between gap-2 border-t pt-2">
              <span class="truncate text-muted-foreground tabular-nums">
                {#if agent.sampledAt}
                  {m.quota_sampled_at({
                    at: formatTimestamp(agent.sampledAt),
                  })}
                {/if}
              </span>
              {#if agentQuotas}
                <Button
                  variant="outline"
                  size="xs"
                  disabled={agentQuotas.refreshing}
                  onclick={() => void agentQuotas.load(true)}
                >
                  <IconRefresh
                    class={[
                      "size-3.5 shrink-0",
                      agentQuotas.refreshing && "animate-spin",
                    ]}
                    aria-hidden="true"
                  />
                  {agentQuotas.refreshing
                    ? m.quota_refreshing()
                    : m.quota_refresh_now()}
                </Button>
              {/if}
            </div>
          </div>
        </Popover.Content>
      </Popover.Root>
    {/each}

    {#if showQuotaError && agentQuotas}
      <Button
        variant="quiet"
        size="xs"
        disabled={agentQuotas.loading || agentQuotas.refreshing}
        onclick={() => void agentQuotas.load(true)}
      >
        <IconRefresh class="size-3.5 shrink-0" aria-hidden="true" />
        <span>{m.quota_load_failed()} · {m.quota_retry()}</span>
      </Button>
    {/if}
  {/if}
</section>
