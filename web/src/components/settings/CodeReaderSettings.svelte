<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import {
    userPreferences,
    changeUserPreferences,
  } from "../../domains/settings/settings.svelte";
  import { defaultCodeReader } from "../../domains/settings/settings-intent";
  import { Button } from "$lib/components/ui/button";
  import { Switch } from "$lib/components/ui/switch";
  import * as Card from "$lib/components/ui/card";
  import PrimaryHostScopeHint from "./PrimaryHostScopeHint.svelte";
  import SettingRow from "./SettingRow.svelte";

  const code = $derived(userPreferences.values.codeReader ?? defaultCodeReader);
  const customized = $derived(
    code.lineNumbers !== defaultCodeReader.lineNumbers ||
      code.diffOverflow !== defaultCodeReader.diffOverflow,
  );
</script>

<Card.Root flat id="code-reader" class="scroll-mt-4">
  <Card.Header>
    <div class="flex flex-wrap items-start justify-between gap-2">
      <div class="space-y-1">
        <Card.Title>{m.s2_code_reader_title()}</Card.Title>
        <Card.Description>{m.s2_code_reader_desc()}</Card.Description>
        <PrimaryHostScopeHint />
      </div>
      {#if customized}
        <Button
          variant="quiet"
          size="sm"
          disabled={!userPreferences.ready}
          onclick={() => changeUserPreferences({ codeReader: null })}
          >{m.s2_code_reset_defaults()}</Button
        >
      {/if}
    </div>
  </Card.Header>
  <Card.Content>
    <fieldset disabled={!userPreferences.ready}>
      <SettingRow
        label={m.s2_code_line_numbers()}
        forId="settings-lines"
        inline
      >
        {#snippet control()}
          <Switch
            id="settings-lines"
            checked={code.lineNumbers === "show"}
            onCheckedChange={(value) =>
              changeUserPreferences({
                codeReader: { ...code, lineNumbers: value ? "show" : "hide" },
              })}
          />
        {/snippet}
      </SettingRow>
      <SettingRow label={m.s2_code_diff_wrap()} forId="settings-wrap" inline>
        {#snippet control()}
          <Switch
            id="settings-wrap"
            checked={code.diffOverflow === "wrap"}
            onCheckedChange={(value) =>
              changeUserPreferences({
                codeReader: {
                  ...code,
                  diffOverflow: value ? "wrap" : "scroll",
                },
              })}
          />
        {/snippet}
      </SettingRow>
    </fieldset>
  </Card.Content>
</Card.Root>
