<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import { Switch } from "$lib/components/ui/switch";
  import { HIGH_PORT_MIN } from "../../domains/workspace/forwards.svelte";
  import {
    changeUserPreferences,
    userPreferences,
  } from "../../domains/settings/settings.svelte";
  import SettingRow from "./SettingRow.svelte";

  const ignoreHighPorts = $derived(
    userPreferences.values.ignoreHighPorts ?? true,
  );
</script>

<SettingRow
  label={m.s2_forward_ignore_high({ port: String(HIGH_PORT_MIN) })}
  forId="ignore-high-ports"
  description={m.s2_forward_ignore_high_help({ port: String(HIGH_PORT_MIN) })}
  descriptionId="ignore-high-ports-help"
  inline
>
  {#snippet control()}
    <Switch
      id="ignore-high-ports"
      checked={ignoreHighPorts}
      disabled={!userPreferences.ready}
      aria-describedby="ignore-high-ports-help"
      onCheckedChange={(checked) =>
        changeUserPreferences({ ignoreHighPorts: checked ? null : false })}
    />
  {/snippet}
</SettingRow>
