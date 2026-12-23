<script lang="ts">
  import {
    terminalFont,
    minFontSize,
    maxFontSize,
  } from "../../hooks/terminal/terminal-font-preference.svelte";
  import { bottomToolbar } from "../../hooks/terminal/bottom-toolbar-preference.svelte";
  import { themePreference } from "../../hooks/settings/theme";
  import { Input } from "$lib/components/ui/input";
  import { Switch } from "$lib/components/ui/switch";
  import * as Card from "$lib/components/ui/card";
  import {
    SegmentedControl,
    SegmentedControlItem,
  } from "$lib/components/ui/segmented-control";
  import { m } from "$lib/paraglide/messages.js";
  import LocaleChoice from "../shared/LocaleChoice.svelte";
  import SettingRow from "./SettingRow.svelte";

  let fontDraft = $state<number | undefined>(undefined);
  const fontInput = $derived(fontDraft ?? terminalFont.size);
  const validFont = $derived(
    Number.isInteger(fontInput) &&
      fontInput >= minFontSize &&
      fontInput <= maxFontSize,
  );
</script>

<Card.Root flat id="appearance" class="scroll-mt-4">
  <Card.Header>
    <Card.Title>{m.s2_appearance_title()}</Card.Title>
    <Card.Description>{m.s2_appearance_desc()}</Card.Description>
  </Card.Header>
  <Card.Content>
    <SettingRow label={m.locale_label()}>
      {#snippet control()}
        <LocaleChoice />
      {/snippet}
    </SettingRow>
    <SettingRow label={m.s2_theme()}>
      {#snippet control()}
        <SegmentedControl
          value={themePreference.value}
          onValueChange={(value) => {
            if (value === "system" || value === "light" || value === "dark") {
              themePreference.set(value);
            }
          }}
          aria-label={m.s2_theme()}
          size="form"
          wrap
        >
          <SegmentedControlItem value="system"
            >{m.s2_theme_system()}</SegmentedControlItem
          >
          <SegmentedControlItem value="light"
            >{m.s2_theme_light()}</SegmentedControlItem
          >
          <SegmentedControlItem value="dark"
            >{m.s2_theme_dark()}</SegmentedControlItem
          >
        </SegmentedControl>
      {/snippet}
    </SettingRow>
    <SettingRow
      label={m.s2_terminal_font_size()}
      forId="settings-font"
      error={!validFont
        ? m.s2_terminal_font_range_err({
            min: String(minFontSize),
            max: String(maxFontSize),
          })
        : undefined}
      showReset={terminalFont.customized}
      resetLabel={m.s2_reset_default_font()}
      onreset={() => {
        fontDraft = undefined;
        terminalFont.reset();
      }}
    >
      {#snippet control()}
        <Input
          id="settings-font"
          type="number"
          class="w-24"
          min={minFontSize}
          max={maxFontSize}
          step={1}
          value={fontInput}
          oninput={(event) => {
            fontDraft = event.currentTarget.valueAsNumber;
            if (validFont) terminalFont.set(fontDraft);
          }}
          onblur={() => (fontDraft = undefined)}
          aria-invalid={!validFont}
          aria-describedby={!validFont ? "settings-font-error" : undefined}
        />
      {/snippet}
    </SettingRow>
    <SettingRow
      label={m.s2_force_softkeys()}
      forId="settings-softkeys"
      inline
      showReset={bottomToolbar.mode !== "auto"}
      resetLabel={m.s2_reset_default_toolbar()}
      onreset={() => bottomToolbar.reset()}
    >
      {#snippet control()}
        <Switch
          id="settings-softkeys"
          checked={bottomToolbar.shown}
          onCheckedChange={(value) => bottomToolbar.set(value)}
        />
      {/snippet}
    </SettingRow>
  </Card.Content>
</Card.Root>
