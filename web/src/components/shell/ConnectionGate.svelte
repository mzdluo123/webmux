<script lang="ts">
  import IconDevices from "~icons/tabler/devices";
  import IconFingerprint from "~icons/tabler/fingerprint";
  import IconKey from "~icons/tabler/key";
  import IconLock from "~icons/tabler/lock";
  import AuthGateFrame from "./AuthGateFrame.svelte";
  import PasskeyContextGuard from "./PasskeyContextGuard.svelte";
  import TokenHelp from "../shared/TokenHelp.svelte";
  import { Button } from "$lib/components/ui/button";
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import { Input } from "$lib/components/ui/input";
  import { Label } from "$lib/components/ui/label";
  import { Separator } from "$lib/components/ui/separator";
  import type { AuthStatus } from "../../contracts/auth-schemas";
  import {
    isWebAuthnSupported,
    localhostRedirectUrl,
  } from "../../platform/webauthn";
  import { m } from "$lib/paraglide/messages.js";

  let {
    mode = "auth",
    authStatus = null,
    checking,
    token = $bindable(""),
    error,
    onconnect,
    onretry,
    onusetoken,
    onpasswordlogin,
    onpasskeylogin,
    onrecoverylogin,
    onopenpair,
  }: {
    mode?: "auth" | "offline" | "storage_error";
    authStatus?: AuthStatus | null;
    checking: boolean;
    token: string;
    error: string;
    onconnect: () => void;
    onretry?: () => void;
    onusetoken?: () => void;
    onpasswordlogin?: (password: string) => void;
    onpasskeylogin?: () => void;
    onrecoverylogin?: (code: string) => void;
    onopenpair?: () => void;
  } = $props();

  let password = $state("");
  let showRecovery = $state(false);
  let recoveryCode = $state("");
  let pendingMethod = $state<"passkey" | "password" | "recovery" | null>(null);

  const localOnlyBlocked = $derived(authStatus?.state === "local_only");
  const managedMode = $derived(authStatus?.state === "ready");
  const activeMethod = $derived(checking ? pendingMethod : null);
  const hostLabel = $derived(authStatus?.hostname || location.host);
  const rpId = $derived(authStatus?.rpId || location.hostname);
  const canUsePasskeyHere = $derived(
    isWebAuthnSupported() &&
      !localhostRedirectUrl() &&
      Boolean(authStatus?.rpIdValid),
  );
  const hasPassword = $derived(Boolean(authStatus?.hasPassword));
  const hasPasskeyHere = $derived(
    Boolean(authStatus?.hasPasskeyForRpId) && canUsePasskeyHere,
  );
  const hasRecoveryCodes = $derived(
    (authStatus?.recoveryCodesRemaining ?? 0) > 0,
  );
</script>

{#if mode === "storage_error"}
  {@render statusNoticeGate(
    m.auth_storage_error_title(),
    m.auth_storage_error_subtitle(),
    "danger",
    m.auth_storage_error_help(),
    authStatus?.error || error,
  )}
{:else if mode === "offline"}
  <AuthGateFrame
    title={m.s1_connection_failed_headline()}
    subtitle={m.s1_connection_failed_subtitle()}
  >
    <div class="space-y-4">
      {#if error}<p role="alert" class="text-destructive">{error}</p>{/if}
      <Button
        type="button"
        class="w-full"
        disabled={checking}
        onclick={() => onretry?.()}
        >{checking
          ? m.s1_connecting_ellipsis()
          : m.s1_connection_retry()}</Button
      >
      {#if onusetoken && !managedMode && !localOnlyBlocked}
        <Button
          type="button"
          variant="ghost"
          class="w-full"
          disabled={checking}
          onclick={onusetoken}>{m.s1_connection_use_token()}</Button
        >
      {/if}
    </div>
  </AuthGateFrame>
{:else if localOnlyBlocked}
  {@render statusNoticeGate(
    m.auth_local_only_blocked_title(),
    m.auth_local_only_blocked_subtitle({ host: hostLabel }),
    "warning",
    m.auth_local_only_blocked_desc(),
    "",
  )}
{:else if managedMode}
  <AuthGateFrame
    title={m.auth_passkey_login_title()}
    subtitle={m.auth_passkey_login_subtitle({ host: hostLabel })}
  >
    <div class="space-y-4">
      {#if !hasPassword}
        <PasskeyContextGuard {authStatus} />
      {/if}

      {#if !hasPassword && canUsePasskeyHere && !authStatus?.hasPasskeyForRpId}
        <InlineNotice tone="info">
          <div class="space-y-1">
            <p class="font-medium">
              {m.auth_no_passkey_for_domain_title({ domain: rpId })}
            </p>
            <p class="text-xs leading-relaxed">
              {m.auth_no_passkey_for_domain_desc()}
            </p>
          </div>
        </InlineNotice>
      {/if}

      {#if error}<p role="alert" class="text-sm text-destructive">
          {error}
        </p>{/if}

      {#if hasPasskeyHere}
        <Button
          type="button"
          class="w-full"
          disabled={checking}
          onclick={() => {
            pendingMethod = "passkey";
            onpasskeylogin?.();
          }}
        >
          <IconFingerprint class="size-4" aria-hidden="true" />
          {activeMethod === "passkey"
            ? m.auth_passkey_signing_in()
            : m.auth_passkey_login_button()}
        </Button>
      {/if}

      {#if hasPassword && onpasswordlogin}
        {#if hasPasskeyHere}
          <Separator />
        {/if}
        <form
          class="space-y-3"
          onsubmit={(event) => {
            event.preventDefault();
            if (password) {
              pendingMethod = "password";
              onpasswordlogin(password);
            }
          }}
        >
          <div class="space-y-1.5">
            <Label for="login-password">{m.auth_password_label()}</Label>
            <Input
              id="login-password"
              type="password"
              bind:value={password}
              placeholder={m.auth_password_placeholder()}
              autocomplete="current-password"
              disabled={checking}
            />
          </div>
          {#if hasPasskeyHere}
            <Button
              type="submit"
              variant="outline"
              class="w-full"
              disabled={checking || !password}
            >
              <IconLock class="size-4" aria-hidden="true" />
              {activeMethod === "password"
                ? m.auth_password_signing_in()
                : m.auth_password_login_button()}
            </Button>
          {:else}
            <Button
              type="submit"
              class="w-full"
              disabled={checking || !password}
            >
              <IconLock class="size-4" aria-hidden="true" />
              {activeMethod === "password"
                ? m.auth_password_signing_in()
                : m.auth_password_login_button()}
            </Button>
          {/if}
        </form>
      {/if}

      {#if onopenpair && canUsePasskeyHere && !hasPasskeyHere}
        {#if hasPassword}
          <Button
            type="button"
            variant="outline"
            class="w-full"
            disabled={checking}
            onclick={onopenpair}
          >
            <IconDevices class="size-4" aria-hidden="true" />
            {m.auth_pair_domain_button()}
          </Button>
        {:else}
          <Button
            type="button"
            class="w-full"
            disabled={checking}
            onclick={onopenpair}
          >
            <IconDevices class="size-4" aria-hidden="true" />
            {m.auth_pair_domain_button()}
          </Button>
        {/if}
      {:else if onopenpair && hasPasskeyHere}
        <Button
          type="button"
          variant="outline"
          class="w-full"
          disabled={checking}
          onclick={onopenpair}
        >
          <IconDevices class="size-4" aria-hidden="true" />
          {m.auth_pair_domain_button()}
        </Button>
      {/if}

      {#if onrecoverylogin && hasRecoveryCodes}
        <div class="pt-1">
          <Button
            type="button"
            variant="ghost"
            size="sm"
            class="w-full"
            aria-expanded={showRecovery}
            onclick={() => {
              showRecovery = !showRecovery;
            }}
          >
            <IconKey class="size-4" aria-hidden="true" />
            {m.auth_use_recovery_code()}
          </Button>
          {#if showRecovery}
            <form
              class="mt-3 space-y-3 rounded-lg border p-3"
              onsubmit={(event) => {
                event.preventDefault();
                if (recoveryCode.trim()) onrecoverylogin(recoveryCode.trim());
              }}
            >
              <div class="space-y-1.5">
                <Label for="recovery-code">{m.auth_recovery_code_label()}</Label
                >
                <Input
                  id="recovery-code"
                  type="text"
                  bind:value={recoveryCode}
                  placeholder={m.auth_recovery_code_placeholder()}
                  autocomplete="one-time-code"
                  disabled={checking}
                />
              </div>
              <Button
                type="submit"
                variant="outline"
                class="w-full"
                disabled={checking || !recoveryCode.trim()}
              >
                {m.auth_recovery_login_button()}
              </Button>
            </form>
          {/if}
        </div>
      {/if}
    </div>
  </AuthGateFrame>
{:else}
  <AuthGateFrame title={m.s1_gate_headline()} subtitle={m.s1_gate_subtitle()}>
    <form
      class="space-y-5"
      onsubmit={(event) => {
        event.preventDefault();
        onconnect();
      }}
    >
      <div class="space-y-2">
        <div class="flex items-center gap-1">
          <Label for="token">{m.s1_shared_token()}</Label>
          <TokenHelp />
        </div>
        <Input
          id="token"
          type="password"
          bind:value={token}
          disabled={checking}
          autocomplete="current-password"
        />
      </div>
      {#if error}<p role="alert" class="text-destructive">{error}</p>{/if}
      <Button type="submit" class="w-full" disabled={checking}
        >{checking ? m.s1_connecting_ellipsis() : m.s1_connect_webmux()}</Button
      >
    </form>
  </AuthGateFrame>
{/if}

{#snippet statusNoticeGate(
  title: string,
  subtitle: string,
  tone: "warning" | "danger",
  message: string,
  detail: string,
)}
  <AuthGateFrame {title} {subtitle}>
    <div class="space-y-4">
      <InlineNotice {tone}>
        <div class="space-y-1">
          <p class="text-xs leading-relaxed">{message}</p>
          {#if detail}
            <p class="font-mono text-xs break-all">{detail}</p>
          {/if}
        </div>
      </InlineNotice>
      <Button
        type="button"
        class="w-full"
        disabled={checking}
        onclick={() => onretry?.()}
      >
        {checking ? m.s1_connecting_ellipsis() : m.auth_retry_status()}
      </Button>
    </div>
  </AuthGateFrame>
{/snippet}
