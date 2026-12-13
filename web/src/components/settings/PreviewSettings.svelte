<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import * as Card from "$lib/components/ui/card";
  import { PreviewSettingsSchema } from "../../contracts/schemas";
  import {
    userPreferences,
    changeUserPreferences,
    saveUserPreferences,
  } from "../../domains/settings/settings.svelte";
  import {
    defaultPreviewSettings,
    previewSettings,
  } from "../../domains/settings/preview-settings.svelte";
  import { selectPreview } from "../../domains/sessions/preview";
  import PrimaryHostScopeHint from "./PrimaryHostScopeHint.svelte";
  import SettingRow from "./SettingRow.svelte";

  let linesDirty = $state(false);
  let skipDirty = $state(false);
  let lines = $state<number | undefined>(previewSettings.lines);
  let skip = $state<number | undefined>(previewSettings.skip);
  const validation = $derived(PreviewSettingsSchema.safeParse({ lines, skip }));
  const customized = $derived(
    previewSettings.lines !== defaultPreviewSettings.lines ||
      previewSettings.skip !== defaultPreviewSettings.skip,
  );
  const example = $derived(
    [
      ...Array.from({ length: 12 }, (_, index) =>
        m.s1_preview_example_line({ line: String(index + 1) }),
      ),
      m.s1_preview_example_status_bar(),
      m.s1_preview_example_prompt(),
    ].join("\n"),
  );
  const preview = $derived(selectPreview(example, previewSettings));

  $effect(() => {
    if (!linesDirty) lines = previewSettings.lines;
    if (!skipDirty) skip = previewSettings.skip;
  });

  async function savePreview(field: "lines" | "skip") {
    const value = field === "lines" ? lines : skip;
    const parsed = PreviewSettingsSchema.safeParse({
      lines: previewSettings.lines,
      skip: previewSettings.skip,
      [field]: value,
    });
    if (!parsed.success) return;
    try {
      await saveUserPreferences({ preview: parsed.data });
      if (field === "lines") linesDirty = false;
      else skipDirty = false;
    } catch {
      /* keep the input; shared status reports the failure */
    }
  }
</script>

<Card.Root flat id="preview" class="scroll-mt-4">
  <Card.Header>
    <div class="flex flex-wrap items-start justify-between gap-2">
      <div class="space-y-1">
        <Card.Title>{m.s1_session_output_preview()}</Card.Title>
        <Card.Description>{m.s1_preview_card_desc()}</Card.Description>
        <PrimaryHostScopeHint />
      </div>
      {#if customized}
        <Button
          variant="quiet"
          size="sm"
          disabled={!userPreferences.ready}
          onclick={() => {
            linesDirty = false;
            skipDirty = false;
            changeUserPreferences({ preview: null });
          }}
          >{m.s1_preview_restore_defaults({
            lines: String(defaultPreviewSettings.lines),
            skip: String(defaultPreviewSettings.skip),
          })}</Button
        >
      {/if}
    </div>
  </Card.Header>
  <Card.Content class="space-y-4">
    <div>
      <SettingRow
        label={m.s1_preview_lines_label()}
        forId="preview-lines"
        description={m.s1_preview_lines_help()}
        descriptionId="preview-lines-help"
      >
        {#snippet control()}
          <Input
            id="preview-lines"
            type="number"
            class="w-24"
            min={1}
            max={50}
            step={1}
            bind:value={lines}
            oninput={() => {
              linesDirty = true;
            }}
            onchange={() => void savePreview("lines")}
            disabled={!userPreferences.ready}
            aria-invalid={!validation.success}
            aria-describedby="preview-lines-help"
          />
        {/snippet}
      </SettingRow>
      <SettingRow
        label={m.s1_preview_skip_label()}
        forId="preview-skip"
        description={m.s1_preview_skip_help()}
        descriptionId="preview-skip-help"
      >
        {#snippet control()}
          <Input
            id="preview-skip"
            type="number"
            class="w-24"
            min={0}
            max={50}
            step={1}
            bind:value={skip}
            oninput={() => {
              skipDirty = true;
            }}
            onchange={() => void savePreview("skip")}
            disabled={!userPreferences.ready}
            aria-invalid={!validation.success}
            aria-describedby="preview-skip-help"
          />
        {/snippet}
      </SettingRow>
    </div>
    {#if !validation.success}
      <p role="alert" class="text-sm text-destructive">
        {m.s1_preview_validation_error()}
      </p>
    {/if}
    <div class="space-y-2">
      <p class="text-sm">
        {m.s1_preview_current_summary({
          skip: String(previewSettings.skip),
          lines: String(previewSettings.lines),
        })}
      </p>
      <p class="text-xs text-muted-foreground">
        {m.s1_preview_example_caption()}
      </p>
      <pre
        aria-label={m.s1_preview_example_aria()}
        style:--preview-lines={previewSettings.lines}
        class="h-preview min-w-0 overflow-hidden bg-muted p-2 font-mono text-xs leading-5 whitespace-pre text-foreground dark:bg-background">{preview ||
          m.s1_preview_empty_placeholder()}</pre>
    </div>
  </Card.Content>
</Card.Root>
