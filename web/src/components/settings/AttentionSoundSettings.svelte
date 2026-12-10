<script lang="ts">
  import { onMount, tick } from "svelte";
  import { m } from "$lib/paraglide/messages.js";
  import IconMusic from "~icons/tabler/music";
  import IconPlayerPlay from "~icons/tabler/player-play";
  import IconTrash from "~icons/tabler/trash";
  import IconUpload from "~icons/tabler/upload";
  import { Button } from "$lib/components/ui/button";
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import { Input } from "$lib/components/ui/input";
  import { Label } from "$lib/components/ui/label";
  import * as Select from "$lib/components/ui/select";
  import { Skeleton } from "$lib/components/ui/skeleton";
  import { Slider } from "$lib/components/ui/slider";
  import {
    attentionSound,
    loadCustomSoundMetadata,
    previewAttentionSound,
    removeCustomAttentionSound,
    updateAttentionSoundSettings,
    uploadCustomAttentionSound,
    type CustomSoundUploadResult,
  } from "../../domains/notifications/attention-sound.svelte";
  import {
    parseSoundChoice,
    type AttentionSoundChoice,
    type AttentionSoundGroup,
  } from "../../domains/notifications/attention-sound";

  let fileInput = $state<HTMLInputElement | null>(null);
  let customControls = $state<HTMLDivElement | null>(null);
  let uploadButton = $state<HTMLElement | null>(null);
  let uploading = $state(false);
  let uploadError = $state("");
  let uploadErrorSeq = $state(0);

  const settings = $derived(attentionSound.settings);
  const customMeta = $derived(attentionSound.customMeta);
  const customLoaded = $derived(attentionSound.customLoaded);
  const hasCustom = $derived(customMeta !== null);

  function optionsForGroup(group: AttentionSoundGroup): {
    readonly value: AttentionSoundChoice;
    readonly label: string;
    readonly disabled?: boolean;
  }[] {
    return [
      { value: "mute", label: m.s2_push_sound_opt_mute() },
      {
        value: "chime",
        label:
          group === "urgent"
            ? m.s2_push_sound_opt_chime()
            : m.s2_push_sound_opt_chime_plain(),
      },
      { value: "ding", label: m.s2_push_sound_opt_ding() },
      { value: "pulse", label: m.s2_push_sound_opt_pulse() },
      { value: "soft", label: m.s2_push_sound_opt_soft() },
      {
        value: "custom",
        label: m.s2_push_sound_opt_custom(),
        disabled: !hasCustom,
      },
    ];
  }

  const groups = $derived<
    {
      readonly id: AttentionSoundGroup;
      readonly triggerId: string;
      readonly descId: string;
      readonly label: string;
      readonly description: string;
      readonly previewLabel: string;
      readonly value: AttentionSoundChoice;
      readonly options: ReturnType<typeof optionsForGroup>;
    }[]
  >([
    {
      id: "urgent",
      triggerId: "attention-sound-urgent",
      descId: "attention-sound-urgent-desc",
      label: m.s2_push_sound_urgent_label(),
      description: m.s2_push_sound_urgent_desc(),
      previewLabel: m.s2_push_sound_urgent_preview(),
      value: settings.urgent,
      options: optionsForGroup("urgent"),
    },
    {
      id: "normal",
      triggerId: "attention-sound-normal",
      descId: "attention-sound-normal-desc",
      label: m.s2_push_sound_normal_label(),
      description: m.s2_push_sound_normal_desc(),
      previewLabel: m.s2_push_sound_normal_preview(),
      value: settings.normal,
      options: optionsForGroup("normal"),
    },
  ]);

  function choiceLabel(
    options: ReturnType<typeof optionsForGroup>,
    choice: AttentionSoundChoice,
  ): string {
    return options.find((option) => option.value === choice)?.label ?? choice;
  }

  function formatBytes(bytes: number): string {
    if (bytes < 1024) return `${bytes} B`;
    if (bytes >= 1024 * 1024) {
      const mib = bytes / (1024 * 1024);
      return `${Number.isInteger(mib) ? mib : mib.toFixed(1)} MiB`;
    }
    return `${Math.max(1, Math.round(bytes / 1024))} KiB`;
  }

  function describeUploadError(
    result: Extract<CustomSoundUploadResult, { ok: false }>,
  ): string {
    switch (result.reason) {
      case "empty":
        return m.s2_push_sound_err_empty();
      case "too-large":
        return m.s2_push_sound_err_too_large();
      case "decode-failed":
        return m.s2_push_sound_err_decode();
      case "too-long":
        return m.s2_push_sound_err_too_long();
      case "storage-failed":
        return m.s2_push_sound_err_storage({
          error: result.detail ?? "",
        });
    }
  }

  function setError(message: string) {
    uploadError = message;
    uploadErrorSeq++;
  }

  function setGroupChoice(group: AttentionSoundGroup, next: string) {
    const choice = parseSoundChoice(next);
    if (!choice) return;
    if (choice === "custom" && !hasCustom) return;
    updateAttentionSoundSettings(
      group === "urgent" ? { urgent: choice } : { normal: choice },
    );
  }

  async function handleFileChange(event: Event) {
    const input = event.currentTarget as HTMLInputElement;
    const file = input.files?.[0];
    input.value = "";
    if (!file) return;
    uploading = true;
    uploadError = "";
    try {
      const result = await uploadCustomAttentionSound(file);
      if (!result.ok) setError(describeUploadError(result));
    } finally {
      uploading = false;
    }
  }

  async function handleRemove() {
    const restoreFocus =
      customControls !== null &&
      customControls.contains(document.activeElement);
    uploading = true;
    uploadError = "";
    try {
      const result = await removeCustomAttentionSound();
      if (!result.ok) {
        setError(m.s2_push_sound_err_delete({ error: result.detail }));
        return;
      }
    } finally {
      uploading = false;
    }
    if (restoreFocus) {
      await tick();
      uploadButton?.focus({ preventScroll: true });
    }
  }

  onMount(() => {
    void loadCustomSoundMetadata();
  });
</script>

<div class="space-y-3" data-attention-sound-settings>
  <div class="space-y-1">
    <p class="text-sm font-medium">{m.s2_push_sound_title()}</p>
    <p class="text-xs text-muted-foreground">{m.s2_push_sound_help()}</p>
  </div>

  <div class="grid gap-3 sm:grid-cols-2">
    {#each groups as group (group.id)}
      <div class="flex min-w-0 flex-col justify-between gap-1.5">
        <div class="space-y-0.5">
          <Label for={group.triggerId}>{group.label}</Label>
          <p id={group.descId} class="text-xs text-muted-foreground">
            {group.description}
          </p>
        </div>
        <div class="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-2">
          <Select.Root
            type="single"
            value={group.value}
            onValueChange={(value) => setGroupChoice(group.id, value)}
            items={group.options}
          >
            <Select.Trigger
              id={group.triggerId}
              aria-label={group.label}
              aria-describedby={group.descId}
              class="w-full min-w-0"
            >
              <span class="truncate"
                >{choiceLabel(group.options, group.value)}</span
              >
            </Select.Trigger>
            <Select.Content>
              {#each group.options as option (option.value)}
                <Select.Item
                  value={option.value}
                  label={option.label}
                  disabled={option.disabled}
                >
                  {option.label}
                </Select.Item>
              {/each}
            </Select.Content>
          </Select.Root>
          <Button
            variant="outline"
            size="icon"
            aria-label={group.previewLabel}
            title={group.previewLabel}
            disabled={group.value === "mute" || settings.volume <= 0}
            onclick={() => void previewAttentionSound(group.id)}
          >
            <IconPlayerPlay aria-hidden="true" />
          </Button>
        </div>
      </div>
    {/each}
  </div>

  <div class="space-y-2">
    <div class="flex items-center justify-between gap-4">
      <span id="attention-sound-volume-label" class="text-sm font-medium"
        >{m.s2_push_sound_volume()}</span
      >
      <output
        for="attention-sound-volume"
        class="text-xs tabular-nums text-muted-foreground"
        >{settings.volume}%</output
      >
    </div>
    <Slider
      id="attention-sound-volume"
      type="single"
      min={0}
      max={100}
      step={1}
      value={settings.volume}
      onValueChange={(value) =>
        updateAttentionSoundSettings({ volume: value }, { persist: false })}
      onValueCommit={(value) => updateAttentionSoundSettings({ volume: value })}
      aria-labelledby="attention-sound-volume-label"
    />
  </div>

  <div class="space-y-2">
    <div class="space-y-0.5">
      <p class="text-sm font-medium">{m.s2_push_sound_custom_label()}</p>
      <p id="attention-sound-custom-help" class="text-xs text-muted-foreground">
        {m.s2_push_sound_custom_help()}
      </p>
    </div>

    <Input
      bind:ref={fileInput}
      type="file"
      accept="audio/*"
      class="hidden"
      aria-label={m.s2_push_sound_custom_upload_aria()}
      onchange={(event) => void handleFileChange(event)}
    />

    <div
      bind:this={customControls}
      class="flex flex-wrap items-center gap-2"
      aria-busy={uploading}
    >
      {#if !customLoaded}
        <Skeleton class="h-8 w-28" />
      {:else if customMeta}
        <span
          class="flex min-w-0 max-w-full items-center gap-1.5 text-xs text-muted-foreground"
          title={customMeta.name}
        >
          <IconMusic aria-hidden="true" class="size-3.5 shrink-0" />
          <span class="truncate text-foreground">{customMeta.name}</span>
          <span class="shrink-0 tabular-nums"
            >({formatBytes(customMeta.size)})</span
          >
        </span>
        <Button
          variant="outline"
          size="sm"
          disabled={uploading}
          aria-describedby="attention-sound-custom-help"
          onclick={() => fileInput?.click()}
        >
          <IconUpload aria-hidden="true" />
          {m.s2_push_sound_custom_replace()}
        </Button>
        <Button
          variant="destructive-outline"
          size="sm"
          disabled={uploading}
          onclick={() => void handleRemove()}
        >
          <IconTrash aria-hidden="true" />
          {m.s2_push_sound_custom_remove()}
        </Button>
      {:else}
        <Button
          bind:ref={uploadButton}
          variant="outline"
          size="sm"
          disabled={uploading}
          aria-describedby="attention-sound-custom-help"
          onclick={() => fileInput?.click()}
        >
          <IconUpload aria-hidden="true" />
          {m.s2_push_sound_custom_upload()}
        </Button>
      {/if}
    </div>
  </div>

  {#if !attentionSound.customAvailable}
    <InlineNotice tone="warning"
      >{m.s2_push_sound_custom_missing()}</InlineNotice
    >
  {/if}
  {#if uploadError}
    {#key uploadErrorSeq}
      <InlineNotice tone="danger">{uploadError}</InlineNotice>
    {/key}
  {/if}
</div>
