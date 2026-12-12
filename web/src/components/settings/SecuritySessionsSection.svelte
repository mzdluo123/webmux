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
      <SecurityListRow>
        <div class="flex flex-wrap items-center gap-2">
          <span class="text-sm font-medium">{sess.name}</span>
          {#if sess.rpId}
            <Badge variant="outline">{sess.rpId}</Badge>
          {/if}
          {#if sess.current}
            <Badge variant="secondary">
              {m.settings_session_current()}
            </Badge>
          {/if}
        </div>
        <p class="text-xs text-muted-foreground">
          {formatDate(sess.lastUsedAt)}
        </p>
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
