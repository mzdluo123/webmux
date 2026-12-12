<script lang="ts">
  import IconFingerprint from "~icons/tabler/fingerprint";
  import IconLock from "~icons/tabler/lock";
  import { Button } from "$lib/components/ui/button";
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import PasswordConfirmFields from "../shared/PasswordConfirmFields.svelte";
  import { m } from "$lib/paraglide/messages.js";

  let {
    busy,
    canUsePasskeyHere,
    onUpgradePassword,
    onUpgradePasskey,
    onError,
  }: {
    busy: boolean;
    canUsePasskeyHere: boolean;
    onUpgradePassword: (password: string) => Promise<boolean>;
    onUpgradePasskey: () => Promise<boolean>;
    onError: (message: string) => void;
  } = $props();

  let password = $state("");
  let confirm = $state("");

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    onError("");
    if (password.length < 8) {
      onError(m.auth_password_too_short());
      return;
    }
    if (password !== confirm) {
      onError(m.auth_password_mismatch());
      return;
    }
    if (await onUpgradePassword(password)) {
      password = "";
      confirm = "";
    }
  }
</script>

<InlineNotice tone="warning">
  <div class="space-y-1">
    <p class="font-medium">{m.settings_local_only_title()}</p>
    <p class="text-xs leading-relaxed">
      {m.settings_local_only_desc()}
    </p>
  </div>
</InlineNotice>

<div class="space-y-4">
  <h3 class="text-sm font-medium">{m.settings_upgrade_heading()}</h3>
  <form
    class="space-y-3 rounded-lg border p-4"
    onsubmit={(e) => void submit(e)}
  >
    <PasswordConfirmFields
      bind:password
      bind:confirm
      passwordId="upgrade-password"
      confirmId="upgrade-password-confirm"
      disabled={busy}
    />
    <div class="flex flex-wrap gap-2">
      <Button type="submit" size="sm" disabled={busy || !password || !confirm}>
        <IconLock class="size-4" aria-hidden="true" />
        {m.settings_upgrade_password_button()}
      </Button>
      {#if canUsePasskeyHere}
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={busy}
          onclick={() => void onUpgradePasskey()}
        >
          <IconFingerprint class="size-4" aria-hidden="true" />
          {m.settings_upgrade_passkey_button()}
        </Button>
      {/if}
    </div>
  </form>
</div>
