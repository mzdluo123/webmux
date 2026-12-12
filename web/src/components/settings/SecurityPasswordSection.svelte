<script lang="ts">
  import IconLock from "~icons/tabler/lock";
  import { Badge } from "$lib/components/ui/badge";
  import { Button } from "$lib/components/ui/button";
  import PasswordConfirmFields from "../shared/PasswordConfirmFields.svelte";
  import { m } from "$lib/paraglide/messages.js";

  let {
    hasPassword,
    canRemove,
    busy,
    onSavePassword,
    onRemovePassword,
    onError,
  }: {
    hasPassword: boolean;
    canRemove: boolean;
    busy: boolean;
    onSavePassword: (password: string) => Promise<boolean>;
    onRemovePassword: () => Promise<boolean>;
    onError: (message: string) => void;
  } = $props();

  let editorOpen = $state(false);
  let nextPassword = $state("");
  let confirmPassword = $state("");

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    onError("");
    if (nextPassword.length < 8) {
      onError(m.auth_password_too_short());
      return;
    }
    if (nextPassword !== confirmPassword) {
      onError(m.auth_password_mismatch());
      return;
    }
    if (await onSavePassword(nextPassword)) {
      nextPassword = "";
      confirmPassword = "";
      editorOpen = false;
    }
  }
</script>

<div class="space-y-3">
  <div class="flex flex-wrap items-center justify-between gap-2">
    <div class="space-y-0.5">
      <div class="flex flex-wrap items-center gap-2">
        <h3 class="text-sm font-medium flex items-center gap-1.5">
          <IconLock class="size-4" aria-hidden="true" />
          {m.settings_password_heading()}
        </h3>
        <Badge variant={hasPassword ? "secondary" : "outline"}>
          {hasPassword
            ? m.settings_password_configured()
            : m.settings_password_not_configured()}
        </Badge>
      </div>
      <p class="text-xs text-muted-foreground">
        {m.settings_password_desc()}
      </p>
    </div>
    <div class="flex flex-wrap items-center gap-2">
      <Button
        type="button"
        variant="outline"
        size="sm"
        disabled={busy}
        onclick={() => {
          editorOpen = !editorOpen;
          nextPassword = "";
          confirmPassword = "";
        }}
      >
        {hasPassword ? m.settings_password_change() : m.settings_password_set()}
      </Button>
      {#if hasPassword && canRemove}
        <Button
          type="button"
          variant="ghost"
          size="sm"
          disabled={busy}
          onclick={() => void onRemovePassword()}
        >
          {m.settings_password_remove()}
        </Button>
      {/if}
    </div>
  </div>

  {#if editorOpen}
    <form
      class="space-y-3 rounded-lg border p-4"
      onsubmit={(e) => void submit(e)}
    >
      <PasswordConfirmFields
        bind:password={nextPassword}
        bind:confirm={confirmPassword}
        passwordId="settings-new-password"
        confirmId="settings-confirm-password"
        passwordLabel={m.settings_password_new_label()}
        disabled={busy}
      />
      <div class="flex flex-wrap gap-2">
        <Button
          type="submit"
          size="sm"
          disabled={busy || !nextPassword || !confirmPassword}
        >
          {m.settings_password_save()}
        </Button>
        <Button
          type="button"
          variant="ghost"
          size="sm"
          disabled={busy}
          onclick={() => {
            editorOpen = false;
          }}
        >
          {m.settings_password_cancel()}
        </Button>
      </div>
    </form>
  {/if}
</div>
