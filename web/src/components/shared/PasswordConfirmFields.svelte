<script lang="ts">
  import { Input } from "$lib/components/ui/input";
  import { Label } from "$lib/components/ui/label";
  import { m } from "$lib/paraglide/messages.js";

  let {
    password = $bindable(""),
    confirm = $bindable(""),
    passwordId,
    confirmId,
    passwordLabel = m.auth_password_label(),
    disabled = false,
  }: {
    password: string;
    confirm: string;
    passwordId: string;
    confirmId: string;
    passwordLabel?: string;
    disabled?: boolean;
  } = $props();
</script>

<div class="space-y-1.5">
  <Label for={passwordId}>{passwordLabel}</Label>
  <Input
    id={passwordId}
    type="password"
    bind:value={password}
    placeholder={m.auth_password_new_placeholder()}
    autocomplete="new-password"
    minlength={8}
    {disabled}
  />
</div>
<div class="space-y-1.5">
  <Label for={confirmId}>{m.auth_password_confirm_label()}</Label>
  <Input
    id={confirmId}
    type="password"
    bind:value={confirm}
    placeholder={m.auth_password_confirm_placeholder()}
    autocomplete="new-password"
    minlength={8}
    {disabled}
  />
</div>
