<script lang="ts">
  import { onDestroy, onMount } from "svelte";
  import CredentialCopyButton from "./CredentialCopyButton.svelte";
  import IconDevices from "~icons/tabler/devices";
  import IconFingerprint from "~icons/tabler/fingerprint";
  import IconPlus from "~icons/tabler/plus";
  import IconTrash from "~icons/tabler/trash";
  import { Badge } from "$lib/components/ui/badge";
  import { Button } from "$lib/components/ui/button";
  import * as Card from "$lib/components/ui/card";
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import { Input } from "$lib/components/ui/input";
  import { Label } from "$lib/components/ui/label";
  import { Separator } from "$lib/components/ui/separator";
  import type {
    AuthAPIToken,
    AuthPasskey,
    AuthSession,
    AuthStatus,
    PairCreateResponse,
  } from "../../contracts/auth-schemas";
  import {
    addPasskey,
    cachedAuthStatus,
    createPairingCode,
    deletePasskey,
    fetchAuthStatus,
    hasValidCachedStepUp,
    listAPITokens,
    listAuthSessions,
    listPasskeys,
    logoutCurrentSession,
    obtainPasskeyStepUpToken,
    regenerateRecoveryCodes,
    removePassword,
    revokeAuthSession,
    revokeOtherAuthSessions,
    setPassword,
    upgradeWithPasskey,
    upgradeWithPassword,
  } from "../../platform/auth-api";
  import { errorMessage } from "../../platform/error";
  import {
    disable as disablePush,
    savedSubscriptionId,
  } from "../../platform/push";
  import {
    defaultDeviceLabel,
    isWebAuthnSupported,
    localhostRedirectUrl,
  } from "../../platform/webauthn";
  import { m } from "$lib/paraglide/messages.js";
  import ApiTokensSection from "./ApiTokensSection.svelte";
  import SecurityListRow from "./SecurityListRow.svelte";
  import SecurityAccessKeyUpgrade from "./SecurityAccessKeyUpgrade.svelte";
  import SecurityPasswordSection from "./SecurityPasswordSection.svelte";
  import SecuritySessionsSection from "./SecuritySessionsSection.svelte";
  import SecurityStepUpDialog from "./SecurityStepUpDialog.svelte";
  import PrimaryHostScopeHint from "./PrimaryHostScopeHint.svelte";

  const initialStatus = cachedAuthStatus();
  let status = $state<AuthStatus | null>(initialStatus);
  let passkeys = $state<AuthPasskey[]>([]);
  let sessions = $state<AuthSession[]>([]);
  let apiTokens = $state<AuthAPIToken[]>([]);
  let loading = $state(initialStatus === null);
  let busy = $state(false);
  let error = $state("");
  let notice = $state("");

  let stepUpOpen = $state(false);
  let stepUpResolver: ((token: string | null) => void) | null = null;

  let pairOpen = $state(false);
  let pairTargetUrl = $state("");
  let pairResult = $state<PairCreateResponse | null>(null);
  let newRecoveryCodes = $state<string[]>([]);

  const canUsePasskeyHere = $derived(
    isWebAuthnSupported() &&
      !localhostRedirectUrl() &&
      Boolean(status?.rpIdValid),
  );
  const canPasskeyStepUp = $derived(
    Boolean(status?.hasPasskeyForRpId) && canUsePasskeyHere,
  );

  async function refresh() {
    if (status === null) loading = true;
    error = "";
    try {
      const st = await fetchAuthStatus();
      status = st;
      if (st.state === "ready") {
        const [pkRes, sessRes, tokRes] = await Promise.all([
          listPasskeys(),
          listAuthSessions(),
          listAPITokens(),
        ]);
        passkeys = pkRes.passkeys;
        sessions = sessRes.sessions;
        apiTokens = tokRes.tokens;
      } else {
        passkeys = [];
        sessions = [];
        apiTokens = [];
      }
    } catch (err) {
      error = errorMessage(err);
    } finally {
      loading = false;
    }
  }

  function promptPasswordStepUp(): Promise<string | null> {
    stepUpOpen = true;
    return new Promise((resolve) => {
      stepUpResolver = resolve;
    });
  }

  async function resolveStepUpToken(): Promise<string | null | undefined> {
    if (hasValidCachedStepUp()) {
      return undefined;
    }
    if (canPasskeyStepUp) {
      try {
        return await obtainPasskeyStepUpToken();
      } catch (err) {
        if (status?.hasPassword) {
          return promptPasswordStepUp();
        }
        throw err;
      }
    }
    if (status?.hasPassword) {
      return promptPasswordStepUp();
    }
    return undefined;
  }

  function finishStepUp(token: string | null) {
    stepUpOpen = false;
    const resolve = stepUpResolver;
    stepUpResolver = null;
    resolve?.(token);
  }

  async function runWithStepUp(
    action: (stepUpToken?: string) => Promise<void>,
  ): Promise<boolean> {
    busy = true;
    error = "";
    notice = "";
    try {
      const resolved = await resolveStepUpToken();
      if (resolved === null) return false;
      await action(resolved);
      await refresh();
      return true;
    } catch (err) {
      error = errorMessage(err);
      return false;
    } finally {
      busy = false;
    }
  }

  async function logout() {
    busy = true;
    // Start removal with this browser's credential. A failed cleanup keeps
    // its retry marker, but cannot delay invalidation of the login.
    if (savedSubscriptionId()) void disablePush().catch(() => undefined);
    try {
      await logoutCurrentSession();
    } catch (cause) {
      error = errorMessage(cause);
    } finally {
      busy = false;
    }
  }

  async function runSimple(action: () => Promise<void>): Promise<boolean> {
    busy = true;
    error = "";
    notice = "";
    try {
      await action();
      await refresh();
      return true;
    } catch (err) {
      error = errorMessage(err);
      return false;
    } finally {
      busy = false;
    }
  }

  function formatDate(iso?: string): string {
    if (!iso) return "";
    const parsed = new Date(iso);
    return Number.isNaN(parsed.getTime()) ? iso : parsed.toLocaleString();
  }

  onMount(() => {
    void refresh();
  });

  onDestroy(() => {
    finishStepUp(null);
  });
</script>

<Card.Root flat id="security" class="scroll-mt-4">
  <Card.Header>
    <Card.Title>{m.settings_nav_security()}</Card.Title>
    <PrimaryHostScopeHint />
  </Card.Header>
  <Card.Content class="space-y-6">
    {#if error}
      <InlineNotice tone="danger">{error}</InlineNotice>
    {/if}
    {#if notice}
      <InlineNotice tone="info">{notice}</InlineNotice>
    {/if}

    {#if !loading && status?.state === "access_key"}
      <SecurityAccessKeyUpgrade
        {busy}
        {canUsePasskeyHere}
        onUpgradePassword={(password) =>
          runSimple(async () => {
            await upgradeWithPassword(password);
          })}
        onUpgradePasskey={() =>
          runSimple(async () => {
            const upgraded = await upgradeWithPasskey(defaultDeviceLabel());
            newRecoveryCodes = upgraded.recoveryCodes;
          })}
        onError={(msg) => {
          error = msg;
        }}
      />
    {:else if !loading && status && status.state !== "ready"}
      <InlineNotice tone="info">
        {m.settings_security_disabled_notice()}
      </InlineNotice>
    {:else if status?.state === "ready"}
      <SecurityPasswordSection
        hasPassword={status.hasPassword}
        canRemove={passkeys.length > 0}
        {busy}
        onSavePassword={(password) =>
          runWithStepUp(async (tok) => {
            await setPassword(password, tok);
            notice = m.settings_password_saved();
          })}
        onRemovePassword={() =>
          runWithStepUp(async (tok) => {
            await removePassword(tok);
          })}
        onError={(msg) => {
          error = msg;
        }}
      />

      <Separator />

      <!-- Passkeys -->
      <div class="space-y-3">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h3 class="text-sm font-medium flex items-center gap-1.5">
            <IconFingerprint class="size-4" aria-hidden="true" />
            {m.settings_passkeys_heading()}
          </h3>
          <div class="flex flex-wrap items-center gap-2">
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={busy || !canUsePasskeyHere}
              onclick={() =>
                void runWithStepUp(async (tok) => {
                  await addPasskey(defaultDeviceLabel(), tok);
                })}
            >
              <IconPlus class="size-4" aria-hidden="true" />
              {m.settings_passkey_add()}
            </Button>
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={busy}
              onclick={() => {
                pairOpen = !pairOpen;
                pairResult = null;
              }}
            >
              <IconDevices class="size-4" aria-hidden="true" />
              {m.settings_passkey_pair()}
            </Button>
          </div>
        </div>

        {#if pairOpen}
          <div class="surface-panel space-y-3 p-4">
            <div class="space-y-1">
              <p class="text-sm font-medium">
                {m.settings_pair_dialog_title()}
              </p>
              <p class="text-xs text-muted-foreground">
                {m.settings_pair_dialog_desc()}
              </p>
            </div>
            <div class="flex flex-col gap-2 sm:flex-row">
              <div class="flex-1 space-y-1">
                <Label for="pair-target-url">
                  {m.settings_pair_target_url_label()}
                </Label>
                <Input
                  id="pair-target-url"
                  type="url"
                  bind:value={pairTargetUrl}
                  placeholder={m.settings_pair_target_url_placeholder()}
                  disabled={busy}
                />
              </div>
              <Button
                type="button"
                size="sm"
                class="sm:self-end"
                disabled={busy}
                onclick={() =>
                  void runWithStepUp(async (tok) => {
                    pairResult = await createPairingCode(
                      pairTargetUrl.trim(),
                      tok,
                    );
                  })}
              >
                {m.settings_pair_generate_button()}
              </Button>
            </div>
            {#if pairResult}
              <div class="surface-inset space-y-2 p-3 text-sm">
                <div class="flex flex-wrap items-center justify-between gap-2">
                  <span class="font-mono text-base font-semibold select-all">
                    {pairResult.displayCode}
                  </span>
                  <div class="flex min-w-0 flex-wrap items-center gap-2">
                    {#key pairResult}
                      <CredentialCopyButton
                        text={pairResult.displayCode}
                        label={m.settings_pair_copy_code()}
                      />
                      {#if pairResult.pairUrl}
                        <CredentialCopyButton
                          text={pairResult.pairUrl}
                          label={m.settings_pair_copy_link()}
                          revealOnFailure
                        />
                      {/if}
                    {/key}
                  </div>
                </div>
              </div>
            {/if}
          </div>
        {/if}

        {#if passkeys.length === 0}
          <p class="text-xs text-muted-foreground">
            {m.settings_passkey_empty()}
          </p>
        {:else}
          <div class="surface-panel divide-y">
            {#each passkeys as pk (pk.id)}
              <SecurityListRow>
                <div class="flex flex-wrap items-center gap-2">
                  <span class="text-sm font-medium break-all">{pk.name}</span>
                  <Badge variant="outline">{pk.rpId}</Badge>
                  <Badge variant="secondary">
                    {pk.backupState
                      ? m.settings_passkey_synced()
                      : m.settings_passkey_device_bound()}
                  </Badge>
                </div>
                <p class="text-xs text-muted-foreground">
                  {pk.lastUsedAt
                    ? m.settings_passkey_last_used({
                        time: formatDate(pk.lastUsedAt),
                      })
                    : m.settings_passkey_never_used()}
                </p>
                {#snippet action()}
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    disabled={busy ||
                      (passkeys.length <= 1 && !status?.hasPassword)}
                    onclick={() =>
                      void runWithStepUp(async (tok) => {
                        await deletePasskey(pk.id, tok);
                      })}
                  >
                    <IconTrash class="size-4" aria-hidden="true" />
                    {m.settings_passkey_delete()}
                  </Button>
                {/snippet}
              </SecurityListRow>
            {/each}
          </div>
        {/if}
      </div>

      <Separator />

      <SecuritySessionsSection
        {sessions}
        recoveryCodesRemaining={status.recoveryCodesRemaining}
        {newRecoveryCodes}
        {busy}
        {formatDate}
        onRevokeSession={(id) =>
          void runSimple(async () => {
            await revokeAuthSession(id);
          })}
        onRevokeOthers={() =>
          void runSimple(async () => {
            await revokeOtherAuthSessions();
          })}
        onLogout={() => void logout()}
        onRegenerateRecovery={() =>
          void runWithStepUp(async (tok) => {
            newRecoveryCodes = await regenerateRecoveryCodes(tok);
          })}
      />

      <Separator />

      <ApiTokensSection
        tokens={apiTokens}
        {busy}
        {formatDate}
        resolveStepUp={status.hasPassword ? resolveStepUpToken : undefined}
        onRefresh={refresh}
        onError={(msg) => {
          error = msg;
        }}
      />
    {/if}
  </Card.Content>
</Card.Root>

{#if stepUpOpen}
  <SecurityStepUpDialog
    onConfirmed={(tok) => finishStepUp(tok)}
    onCancel={() => finishStepUp(null)}
  />
{/if}
