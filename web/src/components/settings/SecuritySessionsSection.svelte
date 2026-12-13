<script lang="ts">
  import IconCopy from "~icons/tabler/copy";
  import IconLogout from "~icons/tabler/logout";
  import IconRefresh from "~icons/tabler/refresh";
  import { Badge } from "$lib/components/ui/badge";
  import { Button } from "$lib/components/ui/button";
  import { Separator } from "$lib/components/ui/separator";
  import type { AuthSession } from "../../contracts/auth-schemas";
  import { copyText } from "../../platform/clipboard";
  import { m } from "$lib/paraglide/messages.js";
  import SecurityListRow from "./SecurityListRow.svelte";

  let {
    sessions,
    recoveryCodesRemaining,
    newRecoveryCodes,
    busy,
    formatDate,
    onRevokeSession,
    onRevokeOthers,
    onLogout,
    onRegenerateRecovery,
  }: {
    sessions: AuthSession[];
    recoveryCodesRemaining: number;
    newRecoveryCodes: string[];
    busy: boolean;
    formatDate: (iso?: string) => string;
    onRevokeSession: (id: string) => void;
    onRevokeOthers: () => void;
    onLogout: () => void;
    onRegenerateRecovery: () => void;
  } = $props();

  interface SessionMetaItem {
    key: string;
    label: string;
    value: string;
    mono?: boolean;
    tabular?: boolean;
    fullWidth?: boolean;
    truncate?: boolean;
  }

  function authMethodLabel(method?: AuthSession["authMethod"]): string {
    switch (method) {
      case "passkey":
        return m.settings_session_method_passkey();
      case "password":
        return m.settings_session_method_password();
      case "pair":
        return m.settings_session_method_pair();
      case "recovery":
        return m.settings_session_method_recovery();
      default:
        return "";
    }
  }

  function sessionDetails(sess: AuthSession): SessionMetaItem[] {
    const items: SessionMetaItem[] = [];
    const lastIp = sess.lastIp?.trim() ?? "";
    const createdIp = sess.createdIp?.trim() ?? "";
    if (lastIp && createdIp && lastIp !== createdIp) {
      items.push({
        key: "lastIp",
        label: m.settings_session_last_ip(),
        value: lastIp,
        mono: true,
      });
      items.push({
        key: "createdIp",
        label: m.settings_session_created_ip(),
        value: createdIp,
        mono: true,
      });
    } else if (lastIp || createdIp) {
      items.push({
        key: "ip",
        label: m.settings_session_ip(),
        value: lastIp || createdIp,
        mono: true,
      });
    }
    if (sess.lastUsedAt) {
      items.push({
        key: "lastUsedAt",
        label: m.settings_session_last_active(),
        value: formatDate(sess.lastUsedAt),
        tabular: true,
      });
    }
    if (sess.createdAt) {
      items.push({
        key: "createdAt",
        label: m.settings_session_signed_in(),
        value: formatDate(sess.createdAt),
        tabular: true,
      });
    }
    if (sess.expiresAt) {
      items.push({
        key: "expiresAt",
        label: m.settings_session_expires(),
        value: formatDate(sess.expiresAt),
        tabular: true,
      });
    }
    const ua = sess.userAgent?.trim() ?? "";
    if (ua) {
      items.push({
        key: "userAgent",
        label: m.settings_session_user_agent(),
        value: ua,
        fullWidth: true,
        truncate: true,
      });
    }
    return items;
  }
</script>

<!-- Active Sessions -->
<div class="space-y-3">
  <div class="flex flex-wrap items-center justify-between gap-2">
    <h3 class="text-sm font-medium">{m.settings_sessions_heading()}</h3>
    <div class="flex flex-wrap gap-2">
      {#if sessions.length > 1}
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={busy}
          onclick={onRevokeOthers}
        >
          {m.settings_session_revoke_others()}
        </Button>
      {/if}
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={busy}
        onclick={onLogout}
      >
        <IconLogout class="size-4" aria-hidden="true" />
        {m.settings_session_logout()}
      </Button>
    </div>
  </div>
  <div class="divide-y rounded-lg border">
    {#each sessions as sess (sess.id)}
      {@const methodLabel = authMethodLabel(sess.authMethod)}
      {@const details = sessionDetails(sess)}
      <SecurityListRow>
        <div class="flex flex-wrap items-center gap-2">
          <span class="text-sm font-medium break-all">{sess.name}</span>
          {#if sess.current}
            <Badge variant="secondary">
              {m.settings_session_current()}
            </Badge>
          {/if}
          {#if sess.rpId}
            <Badge variant="outline">{sess.rpId}</Badge>
          {/if}
          {#if methodLabel}
            <Badge variant="outline">{methodLabel}</Badge>
          {/if}
        </div>
        {#if details.length > 0}
          <dl
            class="mt-1.5 grid grid-cols-1 gap-x-6 gap-y-1 text-xs sm:grid-cols-2"
          >
            {#each details as item (item.key)}
              <div
                class={[
                  "flex min-w-0 items-baseline gap-1.5",
                  item.fullWidth && "sm:col-span-2",
                ]}
              >
                <dt class="shrink-0 text-muted-foreground">{item.label}</dt>
                <dd
                  class={[
                    "min-w-0",
                    item.truncate
                      ? "truncate text-muted-foreground"
                      : "text-foreground",
                    item.mono && "font-mono break-all",
                    item.tabular && "tabular-nums",
                  ]}
                  title={item.truncate ? item.value : undefined}
                >
                  {item.value}
                </dd>
              </div>
            {/each}
          </dl>
        {/if}
        {#snippet action()}
          {#if !sess.current}
            <Button
              type="button"
              variant="ghost"
              size="sm"
              disabled={busy}
              onclick={() => onRevokeSession(sess.id)}
            >
              {m.settings_session_revoke()}
            </Button>
          {/if}
        {/snippet}
      </SecurityListRow>
    {/each}
  </div>
</div>

<Separator />

<!-- Recovery Codes -->
<div class="space-y-3">
  <div class="flex flex-wrap items-center justify-between gap-2">
    <div class="space-y-0.5">
      <h3 class="text-sm font-medium">{m.settings_recovery_heading()}</h3>
      <p class="text-xs text-muted-foreground">
        {m.settings_recovery_remaining({
          count: String(recoveryCodesRemaining),
        })}
      </p>
    </div>
    <Button
      type="button"
      variant="outline"
      size="sm"
      disabled={busy}
      onclick={onRegenerateRecovery}
    >
      <IconRefresh class="size-4" aria-hidden="true" />
      {m.settings_recovery_regenerate()}
    </Button>
  </div>
  {#if newRecoveryCodes.length > 0}
    <div class="space-y-2 rounded-lg border bg-muted/40 p-3">
      <div class="grid grid-cols-2 gap-2 font-mono text-sm">
        {#each newRecoveryCodes as code (code)}
          <span class="select-all text-center">{code}</span>
        {/each}
      </div>
      <Button
        type="button"
        variant="outline"
        size="sm"
        onclick={() => void copyText(newRecoveryCodes.join("\n"))}
      >
        <IconCopy class="size-4" aria-hidden="true" />
        {m.onboarding_recovery_copy()}
      </Button>
    </div>
  {/if}
</div>
