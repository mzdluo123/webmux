<script lang="ts">
  import {
    formatCompactTokens,
    formatResetCountdown,
    formatWindowLabel,
    isResetElapsed,
    LOW_QUOTA_PERCENT,
    quotaWindowTotalTokens,
  } from "../../domains/sessions/agent-quota";
  import type { AgentQuotaEntry } from "../../contracts/schemas";
  import LaunchConfigIcon, {
    hasLaunchIcon,
  } from "../settings/LaunchConfigIcon.svelte";
  import HostPlatformIcon from "./HostPlatformIcon.svelte";
  import { locale } from "$lib/locale";
  import { m } from "$lib/paraglide/messages.js";

  export interface AgentQuotaHostTag {
    readonly id: string;
    readonly name: string;
    readonly platform?: string;
    readonly distro?: string;
  }

  let {
    agent,
    now,
    host,
  }: {
    agent: AgentQuotaEntry;
    now: number;
    host?: AgentQuotaHostTag;
  } = $props();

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

<div
  class="space-y-2 border-t pt-2.5 first:border-t-0 first:pt-0"
  data-agent-quota-card={agent.id}
  data-agent-quota-host={host?.id}
>
  <div class="flex items-center justify-between gap-2">
    <span
      class="inline-flex min-w-0 items-center gap-1.5 font-medium text-foreground"
    >
      {#if hasLaunchIcon(agent.icon)}
        <LaunchConfigIcon icon={agent.icon} size="xs" />
      {/if}
      <span class="truncate">{agent.title}</span>
      {#if host}
        <span
          class="inline-flex min-w-0 shrink items-center gap-1 font-normal text-muted-foreground"
          title={host.name}
        >
          <HostPlatformIcon
            platform={host.platform}
            distro={host.distro}
            name={host.name}
            size="xs"
          />
          <span class="truncate">{host.name}</span>
        </span>
      {/if}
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
    {#each agent.windows as win, i (win.id)}
      {@const winLabel = win.label || formatWindowLabel(win.windowMinutes)}
      {#if win.group && win.group !== agent.windows[i - 1]?.group}
        <p class="font-medium break-words text-foreground">{win.group}</p>
      {/if}
      <div class="space-y-1">
        <div class="flex items-baseline justify-between gap-2">
          <span class="min-w-0 font-medium break-words text-muted-foreground"
            >{winLabel}</span
          >
          {#if agent.mode === "exact_quota" && win.remainingPercent !== undefined && win.usedPercent !== undefined}
            <span
              class={[
                "shrink-0 tabular-nums",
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
