<script lang="ts">
  import { tick } from "svelte";
  import { useDockMotion } from "../../hooks/shared/dock-motion.svelte";
  import IconCode from "~icons/tabler/code";
  import IconCheck from "~icons/tabler/check";
  import IconHistory from "~icons/tabler/history";
  import IconLock from "~icons/tabler/lock";
  import IconChevronRight from "~icons/tabler/chevron-right";
  import IconPencil from "~icons/tabler/pencil";
  import { ListButton } from "$lib/components/ui/list-button";
  import * as InputGroup from "$lib/components/ui/input-group";
  import { joinArgs } from "../../platform/api";
  import { buildSettingsHref } from "../../platform/host-path";
  import {
    featureAvailable,
    featureEnabled,
  } from "../../platform/feature-host.svelte";
  import { getFeatureContributions } from "../../features/context";
  import {
    launchConfigIcon,
    visibleLaunchConfigs,
    type LaunchConfigsState,
  } from "../../domains/settings/launch-configs";
  import type { LaunchSource } from "../../domains/sessions/new-session-defaults";
  import type { SessionView } from "../../contracts/schemas";
  import * as Command from "$lib/components/ui/command";
  import { m } from "$lib/paraglide/messages.js";
  import CustomCommandField from "./CustomCommandField.svelte";
  import { Label } from "$lib/components/ui/label";
  import ChoiceDetails from "../shared/ChoiceDetails.svelte";
  import LaunchConfigIcon from "../settings/LaunchConfigIcon.svelte";
  import { PickerField } from "$lib/components/ui/picker-field";

  // The "what" row of the new-session dialog: saved launch configs and a
  // custom command in one list. Switching keeps both the chosen config and
  // the typed command; only the current source is submitted.
  let {
    launchConfigs,
    source = $bindable(),
    configId = $bindable(),
    command = $bindable(),
    args = $bindable(),
    invalidArgs,
    lastLaunch,
    startSide = $bindable(),
    disabled = false,
    onchoose,
  }: {
    launchConfigs: LaunchConfigsState;
    source: LaunchSource;
    configId: string;
    command: string;
    args: string;
    invalidArgs: boolean;
    lastLaunch: string;
    startSide: SessionView;
    disabled?: boolean;
    /** The user picked a source; defaults must no longer replace it. */
    onchoose: () => void;
  } = $props();
  let open = $state(false);
  const isCustom = $derived(source === "custom");
  let commandPanel = $state<HTMLDivElement | null>(null);
  let manualCustomChange = false;
  useDockMotion(
    () => commandPanel,
    () => isCustom,
    undefined,
    () => {
      const animate = manualCustomChange;
      manualCustomChange = false;
      return animate;
    },
  );
  const providers = getFeatureContributions().creation;
  const chatEnabled = $derived(
    featureAvailable("chat.acp") && !!providers.LaunchStartSideFields,
  );
  let search = $state("");
  // The desktop list stays mounted while closed; each opening starts unfiltered.
  function setOpen(next: boolean) {
    open = next;
    if (!next) search = "";
  }
  const configs = $derived(visibleLaunchConfigs(launchConfigs));
  const loading = $derived(
    launchConfigs.status === "loading" ||
      Boolean(
        launchConfigs.status === "ready" && launchConfigs.agentToolsLoading,
      ),
  );
  const hasSavedConfigs = $derived(
    launchConfigs.status === "ready" && launchConfigs.configs.length > 0,
  );
  const chosen = $derived(
    source === "config"
      ? configs.find((config) => config.id === configId)
      : undefined,
  );

  const selectedLastLaunch = $derived(
    isCustom
      ? lastLaunch === "custom"
      : chosen && lastLaunch === `config:${chosen.id}`,
  );

  async function choose(next: LaunchSource, id = configId) {
    const fromPicker = open;
    if ((source === "custom") !== (next === "custom"))
      manualCustomChange = true;
    source = next;
    configId = id;
    setOpen(false);
    onchoose();
    if (fromPicker) {
      await tick();
      document.getElementById("session-launch")?.focus({ preventScroll: true });
    }
  }
</script>

<div>
  <div class="space-y-2">
    <div class="space-y-2 sm:flex sm:items-center sm:gap-2 sm:space-y-0">
      <Label for="session-launch" class="sm:mr-auto">
        <span class="sr-only">{m.s3_launch_run_label()}</span>
        <span class="text-base font-semibold" aria-hidden="true"
          >{m.s3_launch_command_heading()}</span
        >
      </Label>
      {#if selectedLastLaunch}
        <span
          class="hidden items-center gap-1 text-xs text-muted-foreground sm:flex"
        >
          <IconHistory class="size-4" aria-hidden="true" />{m.s3_last_launch()}
        </span>
      {/if}
      <PickerField
        id="session-launch"
        searchLabel={m.s3_search_launch_method_label()}
        bind:open={() => open, setOpen}
        {disabled}
      >
        {#snippet trigger()}
          {#if chosen}
            <LaunchConfigIcon icon={launchConfigIcon(chosen)} />
            <ChoiceDetails
              primary={chosen.name}
              secondary={joinArgs(chosen.cmd)}
              envCount={chosen.envNames.length}
            />
          {:else if source === "custom"}
            <IconCode
              class="size-4 shrink-0 text-command-custom"
              aria-hidden="true"
            />
            <ChoiceDetails primary={m.s3_custom_command()} />
          {:else if loading}
            <span class="text-sm text-muted-foreground"
              >{m.s3_loading_launch_configs()}</span
            >
          {:else}
            <span class="text-sm text-muted-foreground"
              >{m.s3_select_launch_method()}</span
            >
          {/if}
        {/snippet}
        <Command.Root label={m.s3_launch_method_label()} class="h-auto min-w-0">
          <Command.Input
            bind:value={search}
            placeholder={m.s3_search_launch_configs_placeholder()}
            aria-label={m.s3_search_launch_method_label()}
            autocomplete="off"
            autocapitalize="off"
            autocorrect="off"
            spellcheck={false}
          />
          <Command.List
            aria-label={m.s3_launch_method_list_label()}
            class="max-h-[min(20rem,50dvh)] p-1"
          >
            <Command.Empty>{m.s3_no_matching_launch_configs()}</Command.Empty>
            <Command.Group
              heading={m.s3_launch_configs_heading()}
              value="configs"
            >
              {#if loading}
                <p
                  role="status"
                  class="px-2 py-1.5 text-xs text-muted-foreground"
                >
                  {m.s3_loading_launch_configs()}
                </p>
              {:else if launchConfigs.status === "unavailable"}
                <p class="px-2 py-1.5 text-xs text-destructive wrap-anywhere">
                  {m.s3_launch_configs_unavailable({
                    error: launchConfigs.error,
                  })}
                </p>
              {:else if !configs.length}
                <p class="px-2 py-1.5 text-xs text-muted-foreground">
                  {#if hasSavedConfigs}
                    {m.s3_all_launch_configs_uninstalled()}<a
                      class="text-foreground underline underline-offset-2"
                      href={buildSettingsHref({ hash: "launch-configs" })}
                      >{m.s3_go_settings_manage_launch()}</a
                    >
                  {:else}
                    {m.s3_no_launch_configs_yet()}<a
                      class="text-foreground underline underline-offset-2"
                      href={buildSettingsHref({ hash: "launch-configs" })}
                      >{m.s3_go_settings_create_launch()}</a
                    >
                  {/if}
                </p>
              {/if}
              {#each configs as config (config.id)}
                <Command.Item
                  value="config:{config.id}"
                  keywords={[config.name, joinArgs(config.cmd)]}
                  data-checked={chosen?.id === config.id}
                  onSelect={() => choose("config", config.id)}
                  disabled={config.chat && !chatEnabled}
                >
                  <LaunchConfigIcon icon={launchConfigIcon(config)} />
                  <ChoiceDetails
                    primary={config.name}
                    secondary={joinArgs(config.cmd)}
                    envCount={config.envNames.length}
                  />
                  {#if config.chat && !chatEnabled}
                    <span class="text-xs text-muted-foreground"
                      >{featureEnabled("chat")
                        ? m.s3_chat_temporarily_unavailable()
                        : m.s3_chat_feature_disabled()}</span
                    >
                  {/if}
                </Command.Item>
              {/each}
            </Command.Group>
            <Command.Group heading={m.s3_other_heading()} value="other">
              <Command.Item
                value="custom"
                keywords={[m.s3_custom_command(), "custom"]}
                data-checked={source === "custom"}
                onSelect={() => choose("custom")}
              >
                <IconCode class="text-command-custom" aria-hidden="true" />
                <span class="text-sm">{m.s3_custom_command_ellipsis()}</span>
              </Command.Item>
            </Command.Group>
          </Command.List>
        </Command.Root>
      </PickerField>
    </div>
    <div class="hidden sm:block">
      <div class="max-h-44 overflow-y-auto">
        {#each configs as config (config.id)}
          {@const active = config.id === chosen?.id}
          {@const unavailable = config.chat && !chatEnabled}
          <ListButton
            variant="compact-row"
            aria-current={active}
            disabled={disabled || unavailable}
            title={joinArgs(config.cmd)}
            onclick={() => choose("config", config.id)}
          >
            <LaunchConfigIcon icon={launchConfigIcon(config)} />
            <span class="min-w-0 flex-1 truncate text-sm leading-7"
              >{config.name}</span
            >
            {#if unavailable}
              <span class="text-xs text-muted-foreground"
                >{featureEnabled("chat")
                  ? m.s3_chat_temporarily_unavailable()
                  : m.s3_chat_feature_disabled()}</span
              >
            {:else if config.envNames.length}
              <span class="text-xs text-muted-foreground"
                >{m.s1_env_var_count({ count: config.envNames.length })}</span
              >
            {/if}
            {#if active}<IconCheck
                class="size-4 shrink-0 text-primary"
                aria-hidden="true"
              />{/if}
          </ListButton>
        {/each}
      </div>
      <ListButton
        variant="compact-row"
        aria-current={isCustom}
        {disabled}
        onclick={() => choose("custom")}
      >
        <IconCode class="size-5 text-command-custom" aria-hidden="true" />
        <span class="flex-1 text-sm leading-7">{m.s3_custom_command()}</span>
        {#if isCustom}<IconCheck
            class="size-4 shrink-0 text-primary"
            aria-hidden="true"
          />{/if}
      </ListButton>
    </div>
    {#if chosen}
      {@const preview = joinArgs(chosen.cmd)}
      <InputGroup.Root variant="command">
        <InputGroup.Addon>
          <IconChevronRight aria-hidden="true" />
        </InputGroup.Addon>
        <code
          class={[
            "min-w-0 truncate px-2 text-sm",
            chosen.chatSupport.agent ? "max-w-1/2" : "flex-1",
          ]}
          title={preview}>{preview}</code
        >
        {#if chosen.chatSupport.agent}
          <InputGroup.Input
            mono
            bind:value={args}
            {disabled}
            aria-label={m.s3_launch_extra_args()}
            placeholder={m.s3_launch_extra_args()}
            aria-invalid={invalidArgs}
            aria-describedby={invalidArgs
              ? "launch-extra-args-error"
              : undefined}
            autocomplete="off"
            autocorrect="off"
            autocapitalize="off"
            spellcheck={false}
          />
          <InputGroup.Addon align="inline-end"
            ><IconPencil aria-hidden="true" /></InputGroup.Addon
          >
        {:else}
          <InputGroup.Addon
            align="inline-end"
            title={m.s3_args_require_agent()}
          >
            <IconLock aria-hidden="true" /><span class="sr-only"
              >{m.s3_args_require_agent()}</span
            >
          </InputGroup.Addon>
        {/if}
      </InputGroup.Root>
      {#if invalidArgs}<p
          id="launch-extra-args-error"
          role="alert"
          class="text-xs text-destructive"
        >
          {m.s3_invalid_agent_args()}
        </p>{/if}
    {/if}
    {#if source === "unset" && launchConfigs.status === "unavailable"}
      <p role="alert" class="text-sm text-destructive">
        {m.s3_launch_store_unavailable({ error: launchConfigs.error })}
      </p>
    {:else if source === "unset" && launchConfigs.status === "ready" && !loading}
      <p role="status" class="text-sm text-muted-foreground">
        {m.s3_launch_config_deleted_reselect()}
      </p>
    {/if}
  </div>
  <div
    bind:this={commandPanel}
    hidden={!isCustom}
    inert={!isCustom}
    class="flow-root"
  >
    <div class="pt-2"><CustomCommandField bind:command {disabled} /></div>
  </div>
  {#if chosen?.chat && chatEnabled && providers.LaunchStartSideFields}
    <div class="pt-2">
      <providers.LaunchStartSideFields
        bind:startSide
        support={chosen.chatSupport}
        ternChat={chosen.ternChat}
        {disabled}
      />
    </div>
  {/if}
</div>
