<script lang="ts">
  import { Button } from "$lib/components/ui/button";
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import { Input } from "$lib/components/ui/input";
  import { Label } from "$lib/components/ui/label";
  import { ResponsiveDialog } from "$lib/components/ui/responsive-dialog";
  import { stepUpWithPassword } from "../../platform/auth-api";
  import { errorMessage } from "../../platform/error";
  import { m } from "$lib/paraglide/messages.js";

  let {
    onConfirmed,
    onCancel,
  }: {
    onConfirmed: (token: string) => void;
    onCancel: () => void;
  } = $props();

  let password = $state("");
  let busy = $state(false);
  let error = $state("");

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    if (!password) return;
    busy = true;
    error = "";
    try {
      const token = await stepUpWithPassword(password);
      onConfirmed(token);
    } catch (err) {
      error = errorMessage(err);
    } finally {
      busy = false;
    }
  }
</script>

<ResponsiveDialog
  title={m.settings_step_up_title()}
  description={m.settings_step_up_desc()}
  {busy}
  onclose={onCancel}
>
  <form class="space-y-4" onsubmit={(e) => void submit(e)}>
    {#if error}
      <InlineNotice tone="danger">{error}</InlineNotice>
    {/if}
    <div class="space-y-1.5">
      <Label for="step-up-password">{m.auth_password_label()}</Label>
      <Input
        id="step-up-password"
        type="password"
        bind:value={password}
        placeholder={m.auth_password_placeholder()}
        autocomplete="current-password"
        disabled={busy}
      />
    </div>
    <div class="flex flex-wrap justify-end gap-2">
      <Button type="button" variant="ghost" disabled={busy} onclick={onCancel}>
        {m.settings_password_cancel()}
      </Button>
      <Button type="submit" disabled={busy || !password}>
        {m.settings_step_up_confirm()}
      </Button>
    </div>
  </form>
</ResponsiveDialog>
