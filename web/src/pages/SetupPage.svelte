<script lang="ts">
  import { onMount } from "svelte";
  import IconDeviceDesktop from "~icons/tabler/device-desktop";
  import IconFingerprint from "~icons/tabler/fingerprint";
  import IconLock from "~icons/tabler/lock";
  import AuthGateFrame from "../components/shell/AuthGateFrame.svelte";
  import PasswordConfirmFields from "../components/shared/PasswordConfirmFields.svelte";
  import { Badge } from "$lib/components/ui/badge";
  import { Button } from "$lib/components/ui/button";
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import { Input } from "$lib/components/ui/input";
  import { Label } from "$lib/components/ui/label";
  import {
    SegmentedControl,
    SegmentedControlItem,
  } from "$lib/components/ui/segmented-control";
  import { Separator } from "$lib/components/ui/separator";
  import type { AuthStatus } from "../contracts/auth-schemas";
  import {
    consumeAuthFragment,
    setupLocalOnly,
    setupWithPasskey,
    setupWithPassword,
  } from "../platform/auth-api";
  import { errorMessage } from "../platform/error";
  import {
    defaultDeviceLabel,
    isWebAuthnSupported,
    localhostRedirectUrl,
  } from "../platform/webauthn";
  import { m } from "$lib/paraglide/messages.js";

  let {
    authStatus,
    oncomplete,
  }: {
    authStatus: AuthStatus | null;
    oncomplete: () => void | Promise<void>;
  } = $props();

  let method = $state<"password" | "passkey">("password");
  let claimCode = $state("");
  let password = $state("");
  let confirmPassword = $state("");
  let passkeyName = $state(defaultDeviceLabel());
  let busy = $state<"password" | "passkey" | "local" | null>(null);
  let error = $state("");

  const hostLabel = $derived(authStatus?.hostname || location.host);
  const rpId = $derived(authStatus?.rpId || location.hostname);
  const requiresClaim = $derived(Boolean(authStatus?.requiresClaimCode));
  const canLocalOnly = $derived(Boolean(authStatus?.canLocalOnly));
  const canCreatePasskey = $derived(
    isWebAuthnSupported() &&
      !localhostRedirectUrl() &&
      Boolean(authStatus?.rpIdValid),
  );
  const subtitle = $derived(
    requiresClaim
      ? m.setup_page_subtitle_remote({ host: hostLabel })
      : m.setup_page_subtitle_local({ host: hostLabel }),
  );
  const activeMethod = $derived(canCreatePasskey ? method : "password");

  async function handlePasswordSetup(event: SubmitEvent) {
    event.preventDefault();
    error = "";
    if (requiresClaim && !claimCode.trim()) return;
    if (password.length < 8) {
      error = m.auth_password_too_short();
      return;
    }
    if (password !== confirmPassword) {
      error = m.auth_password_mismatch();
      return;
    }
    busy = "password";
    try {
      await setupWithPassword(password, claimCode.trim());
      await oncomplete();
    } catch (err) {
      error = errorMessage(err);
    } finally {
      busy = null;
    }
  }

  async function handlePasskeySetup(event: SubmitEvent) {
    event.preventDefault();
    error = "";
    if (!canCreatePasskey) return;
    if (requiresClaim && !claimCode.trim()) return;
    busy = "passkey";
    try {
      await setupWithPasskey(
        passkeyName.trim() || defaultDeviceLabel(),
        claimCode.trim(),
      );
      await oncomplete();
    } catch (err) {
      error = errorMessage(err);
    } finally {
      busy = null;
    }
  }

  async function handleLocalOnly() {
    if (!canLocalOnly) return;
    error = "";
    busy = "local";
    try {
      await setupLocalOnly();
      await oncomplete();
    } catch (err) {
      error = errorMessage(err);
    } finally {
      busy = null;
    }
  }

  onMount(() => {
    // Seamlessly move loopback IP visits (127.0.0.1 / [::1]) to localhost so
    // WebAuthn Passkeys work immediately without a manual switch screen.
    const redirect = localhostRedirectUrl();
    if (redirect) {
      location.replace(redirect);
      return;
    }
    const fromHash =
      consumeAuthFragment("#code=") || consumeAuthFragment("#setup=");
    if (fromHash) {
      claimCode = fromHash;
    }
  });
</script>

<AuthGateFrame title={m.setup_page_title()} {subtitle}>
  <div class="space-y-5">
    {#if error}
      <InlineNotice tone="danger">{error}</InlineNotice>
    {/if}

    {#if requiresClaim}
      <div class="space-y-2">
        <Label for="setup-claim-code">{m.setup_claim_code_label()}</Label>
        <Input
          id="setup-claim-code"
          type="text"
          bind:value={claimCode}
          placeholder={m.onboarding_setup_code_placeholder()}
          autocomplete="one-time-code"
          disabled={busy !== null}
        />
        <p class="text-xs text-muted-foreground leading-relaxed">
          {m.setup_claim_code_hint()}
        </p>
      </div>
    {/if}

    {#if canCreatePasskey}
      <SegmentedControl
        bind:value={method}
        size="form"
        disabled={busy !== null}
        aria-label={m.setup_method_label()}
      >
        <SegmentedControlItem value="password">
          {m.setup_method_password()}
        </SegmentedControlItem>
        <SegmentedControlItem value="passkey">
          {m.setup_method_passkey()}
        </SegmentedControlItem>
      </SegmentedControl>
    {/if}

    {#if activeMethod === "password"}
      <form class="space-y-4" onsubmit={(e) => void handlePasswordSetup(e)}>
        <p class="text-xs text-muted-foreground leading-relaxed">
          {m.setup_password_hint()}
        </p>
        <PasswordConfirmFields
          bind:password
          bind:confirm={confirmPassword}
          passwordId="setup-password"
          confirmId="setup-password-confirm"
          disabled={busy !== null}
        />
        <Button
          type="submit"
          class="w-full"
          disabled={busy !== null ||
            !password ||
            !confirmPassword ||
            (requiresClaim && !claimCode.trim())}
        >
          <IconLock class="size-4" aria-hidden="true" />
          {busy === "password"
            ? m.setup_password_submitting()
            : m.setup_password_submit()}
        </Button>
      </form>
    {:else}
      <form class="space-y-4" onsubmit={(e) => void handlePasskeySetup(e)}>
        <div class="flex flex-wrap items-center gap-2 text-xs">
          <span class="text-muted-foreground leading-relaxed">
            {m.setup_passkey_hint({ domain: rpId })}
          </span>
          <Badge variant="outline">{rpId}</Badge>
        </div>
        <div class="space-y-2">
          <Label for="setup-passkey-name">
            {m.onboarding_passkey_name_label()}
          </Label>
          <Input
            id="setup-passkey-name"
            type="text"
            bind:value={passkeyName}
            disabled={busy !== null}
          />
        </div>
        <Button
          type="submit"
          class="w-full"
          disabled={busy !== null || (requiresClaim && !claimCode.trim())}
        >
          <IconFingerprint class="size-4" aria-hidden="true" />
          {busy === "passkey"
            ? m.onboarding_passkey_creating()
            : m.setup_passkey_submit()}
        </Button>
      </form>
    {/if}

    {#if canLocalOnly}
      <Separator />
      <div class="space-y-3">
        <p class="text-xs text-muted-foreground leading-relaxed">
          {m.setup_local_only_hint()}
        </p>
        <Button
          type="button"
          variant="outline"
          class="w-full"
          disabled={busy !== null}
          onclick={() => void handleLocalOnly()}
        >
          <IconDeviceDesktop class="size-4" aria-hidden="true" />
          {busy === "local"
            ? m.setup_local_only_submitting()
            : m.setup_local_only_button()}
        </Button>
      </div>
    {/if}
  </div>
</AuthGateFrame>
