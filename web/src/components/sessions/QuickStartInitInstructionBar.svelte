<script lang="ts">
  import IconNotes from "~icons/tabler/notes";
  import { Button } from "$lib/components/ui/button";
  import { Checkbox } from "$lib/components/ui/checkbox";
  import { Label } from "$lib/components/ui/label";
  import * as Popover from "$lib/components/ui/popover";
  import { m } from "$lib/paraglide/messages.js";
  import {
    expandInitInstruction,
    usesArtifactDir,
    parseQuickCommands,
  } from "../../domains/settings/quick-commands";
  import { userPreferences } from "../../domains/settings/settings.svelte";
  import { featureAvailable } from "../../platform/feature-host.svelte";
  import type { Repository } from "../../contracts/schemas";

  let {
    compact = false,
    repository,
    sending,
    useInstruction,
    onchange,
  }: {
    compact?: boolean;
    repository: Repository;
    sending: boolean;
    useInstruction: boolean;
    onchange: (use: boolean) => void;
  } = $props();

  const instructionPreview = $derived(
    expandInitInstruction(
      repository.initInstruction ?? "",
      featureAvailable("quick-commands.send")
        ? (userPreferences.values.quickCommands ?? parseQuickCommands(""))
        : [],
    ),
  );
</script>

<div
  class={[
    "flex items-center gap-2 border-b px-3 py-1",
    compact && "composer-mobile:hidden",
  ]}
>
  <Checkbox
    id="use-init-instruction"
    disabled={sending}
    bind:checked={() => useInstruction, onchange}
  />
  <Label for="use-init-instruction">{m.s3_use_init_instruction()}</Label>
  <Popover.Root>
    <Popover.Trigger>
      {#snippet child({ props })}
        <Button
          {...props}
          variant="quiet"
          size="xs"
          title={m.s3_qs_init_preview_title()}
          ><IconNotes aria-hidden="true" />{m.s3_preview()}</Button
        >
      {/snippet}
    </Popover.Trigger>
    <Popover.Content
      align="start"
      class="max-h-[min(24rem,var(--bits-popover-content-available-height))] w-80 max-w-[calc(100vw-1rem)] overflow-y-auto"
    >
      <p class="font-medium">
        {m.s3_qs_init_repo_heading({ name: repository.name })}
      </p>
      <p class="whitespace-pre-wrap wrap-anywhere text-muted-foreground">
        {instructionPreview.hasUser
          ? instructionPreview.text.replaceAll(
              "{{user}}",
              m.s3_init_user_placeholder(),
            )
          : instructionPreview.text}
      </p>
      <div class="space-y-2 text-xs wrap-anywhere text-muted-foreground">
        <p
          class="text-warning"
          role="status"
          hidden={!instructionPreview.missing.length}
        >
          {#if instructionPreview.missing.length}
            {m.s3_qs_init_missing_commands({
              names: instructionPreview.missing
                .map((name) => `{{${name}}}`)
                .join(m.s3_list_separator()),
            })}
          {/if}
        </p>
        {#if !instructionPreview.hasUser}
          <p>{m.s3_qs_init_no_user_token({ token: "{{user}}" })}</p>
        {/if}
        {#if usesArtifactDir(instructionPreview.text)}
          <p>{m.s3_qs_init_dir_token({ token: "{{dir}}" })}</p>
        {/if}
        {#if instructionPreview.hasWebmux}
          <p>{m.s3_qs_init_webmux_token({ token: "{{webmux}}" })}</p>
        {/if}
        <p>{m.s3_qs_init_footer_hint()}</p>
      </div>
    </Popover.Content>
  </Popover.Root>
</div>
