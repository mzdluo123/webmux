<script lang="ts">
  import { tick, type Snippet } from "svelte";
  import type {
    AgentConnector,
    Repository,
    Project,
    SessionView,
  } from "../../contracts/schemas";
  import {
    visibleLaunchConfigs,
    type LaunchConfigsState,
  } from "../../domains/settings/launch-configs";
  import {
    formatSubmitButtonLabel,
    buildNewSessionSummary,
    formatLocationSummaryText,
    resolveEntryPreset,
    resolvePreferredStartBranch,
    type LaunchEntry,
    type LaunchSource,
  } from "../../domains/sessions/new-session-defaults";
  import type { SplitDirection } from "../../domains/terminal/terminal-layout";
  import {
    featureAvailable,
    featureEnabled,
  } from "../../platform/feature-host.svelte";
  import type {
    CreationContributions,
    CreationLocationProps,
  } from "../../features/context";
  import IconFolder from "~icons/tabler/folder";
  import { m } from "$lib/paraglide/messages.js";
  import ChoiceDetails from "../shared/ChoiceDetails.svelte";
  import { Button } from "$lib/components/ui/button";
  import { ListButton } from "$lib/components/ui/list-button";
  import { Checkbox } from "$lib/components/ui/checkbox";
  import { Label } from "$lib/components/ui/label";
  import SplitDirectionChoice from "../terminal/SplitDirectionChoice.svelte";
  import DirectoryInput from "../shared/DirectoryInput.svelte";
  import type { FirstMessage } from "../../hooks/sessions/first-message.svelte";
  import FirstMessageFields from "./FirstMessageFields.svelte";
  import CustomCommandField from "./CustomCommandField.svelte";

  interface Props extends Omit<CreationLocationProps, "newWorktreeSummary"> {
    providers: CreationContributions;
    project?: Project;
    onprojectchange?: () => void;
    busy: boolean;
    fieldsRepository: Repository | undefined;
    worktreeFields: { isReady: () => boolean } | undefined;
    entry: LaunchEntry | undefined;
    newPath: string;
    branchMode: "new" | "existing";
    branch: string;
    base: string;
    startBranch: string;
    workspaceEnabled: boolean;
    intent: "session" | "worktree";
    withSession: boolean;
    treeOnly: boolean;
    launchConfigs: LaunchConfigsState;
    source: LaunchSource;
    configId: string;
    command: string;
    args: string;
    invalidArgs: boolean;
    startSide: SessionView;
    onlaunchchoose: () => void;
    lastLaunch: string;
    instructionRepository: Repository | undefined;
    hasInstruction: boolean;
    useInstruction: boolean;
    message: FirstMessage;
    startsOnChat: boolean;
    split: boolean;
    direction: SplitDirection;
    nameField?: Snippet;
    creatingTreeOnly: boolean;
    error: string;
    /** Opens the session a failed create left running, when there is one. */
    onopencreated?: () => void;
    missingConnector: AgentConnector | undefined;
    targetReady: boolean;
    commandReady: boolean;
    oncreate: (onlyTree: boolean) => void;
    onterminalcreate: () => void;
    onclose: () => void;
  }

  let {
    providers,
    project,
    onprojectchange,
    repositories,
    scope,
    recent,
    preferredRepositoryId,
    createdTree,
    onremove,
    kind = $bindable(),
    cwd = $bindable(),
    repositoryId = $bindable(),
    worktreeId = $bindable(),
    busy,
    fieldsRepository,
    worktreeFields = $bindable(),
    entry,
    newPath = $bindable(),
    branchMode = $bindable(),
    branch = $bindable(),
    base = $bindable(),
    startBranch = $bindable(),
    workspaceEnabled,
    intent,
    withSession = $bindable(),
    treeOnly,
    launchConfigs,
    source = $bindable(),
    configId = $bindable(),
    command = $bindable(),
    args = $bindable(),
    invalidArgs,
    startSide = $bindable(),
    onlaunchchoose,
    lastLaunch,
    instructionRepository,
    hasInstruction,
    useInstruction = $bindable(),
    message,
    startsOnChat,
    split,
    direction = $bindable(),
    nameField,
    creatingTreeOnly,
    error,
    onopencreated,
    missingConnector,
    targetReady,
    commandReady,
    oncreate,
    onterminalcreate,
    onclose,
  }: Props = $props();
  let worktreeFieldset = $state<HTMLFieldSetElement>();

  async function selectLocation(next: CreationLocationProps["kind"]) {
    const changed = kind !== next;
    kind = next;
    if (!changed || next !== "new-worktree") return;
    await tick();
    // The inline picker releases its list after the new fields mount.
    await new Promise<void>((resolve) =>
      requestAnimationFrame(() => requestAnimationFrame(() => resolve())),
    );
    if (kind !== next) return;
    const branchField = worktreeFieldset?.querySelector(
      "#worktree-branch, #existing-branch",
    );
    branchField?.scrollIntoView({ block: "nearest", inline: "nearest" });
  }

  const repository = $derived(
    repositories.find((item) => item.id === repositoryId),
  );
  const worktree = $derived(
    createdTree?.id === worktreeId
      ? createdTree
      : repository?.worktrees.find((item) => item.id === worktreeId),
  );
  const chosenConfig = $derived(
    source === "config"
      ? visibleLaunchConfigs(launchConfigs).find((item) => item.id === configId)
      : undefined,
  );
  const treeTargetMissing = $derived(treeOnly && kind !== "new-worktree");
  const sessionReady = $derived(
    commandReady && !message.problem && !message.uploads?.progress,
  );
  const newWorktreeSummary = $derived(
    branchMode === "new"
      ? `${branch || m.s3_new_branch_fallback()} ← ${startBranch || "…"}`
      : m.s3_existing_branch_summary({
          branch: branch || m.s3_unselected_fallback(),
        }),
  );
  const locationText = $derived(
    formatLocationSummaryText(kind, cwd, repository, worktree, branch),
  );
  const summary = $derived(
    buildNewSessionSummary({
      treeTargetMissing,
      targetReady,
      treeOnly,
      kind,
      locationText,
      commandReady,
      source,
      chosenConfig,
      command,
    }),
  );
</script>

<form
  id="new-session"
  class="min-w-0"
  onsubmit={(event) => (event.preventDefault(), oncreate(treeOnly))}
>
  <fieldset disabled={busy} class="min-w-0 space-y-4">
    <div
      class={[
        "grid min-w-0 gap-2 border-y",
        !treeOnly && "md:grid-cols-[minmax(0,3fr)_minmax(17rem,2fr)] md:gap-0",
      ]}
    >
      <div
        class={[
          "min-w-0 space-y-3 pt-3 md:pt-4",
          !treeOnly && "md:pr-4 lg:pr-6",
          treeOnly ? "pb-4" : "md:pb-4",
        ]}
      >
        {#if project}
          <div class="min-w-0 space-y-2">
            {#if onprojectchange}
              <ListButton
                variant="option"
                aria-label={m.s3_change_project_label()}
                title={project.path}
                onclick={onprojectchange}
              >
                <IconFolder aria-hidden="true" />
                <ChoiceDetails
                  primary={project.name}
                  secondary={project.path}
                />
              </ListButton>
            {:else}<div class="flex min-w-0 items-center gap-2">
                <IconFolder aria-hidden="true" /><ChoiceDetails
                  primary={project.name}
                  secondary={project.path}
                />
              </div>{/if}
            {#if project.error}<p
                role="status"
                class="break-words text-sm text-destructive"
              >
                {project.error}
              </p>{/if}
          </div>
        {/if}
        {#if workspaceEnabled && providers.LocationPicker && (!project || project.repositoryId)}
          <providers.LocationPicker
            {repositories}
            {scope}
            {recent}
            {preferredRepositoryId}
            {createdTree}
            {newWorktreeSummary}
            {onremove}
            bind:kind={() => kind, selectLocation}
            bind:cwd
            bind:repositoryId
            bind:worktreeId
            disabled={busy}
            projectScoped={!!project}
          />
        {:else if project?.repositoryId}
          <p role="status" class="text-sm text-muted-foreground">
            {m.s3_project_git_location_unavailable()}
          </p>
        {:else if !project}
          <div class="space-y-2">
            <Label for="cwd">{m.s3_working_directory()}</Label>
            <DirectoryInput
              bind:value={cwd}
              Picker={featureAvailable("files.upload")
                ? providers.DirectoryPicker
                : undefined}
            />
          </div>
        {/if}
        {#if featureEnabled("files") && (!featureAvailable("files.upload") || !providers.DirectoryPicker)}
          <p role="status" class="text-sm text-muted-foreground">
            {m.s3_files_temporarily_unavailable_hint()}
          </p>
        {/if}
        {#if featureEnabled("chat") && (!featureAvailable("chat.acp") || !providers.LaunchStartSideFields)}
          <p role="status" class="text-sm text-muted-foreground">
            {m.s3_chat_temporarily_unavailable_hint()}
          </p>
        {/if}
        {#if workspaceEnabled && fieldsRepository && providers.WorktreeCreateFields}
          <fieldset
            bind:this={worktreeFieldset}
            disabled={busy || kind !== "new-worktree"}
            hidden={kind !== "new-worktree"}
            class="min-w-0"
          >
            {#key fieldsRepository.id}<providers.WorktreeCreateFields
                bind:this={worktreeFields}
                repository={fieldsRepository}
                preferredStartBranch={resolvePreferredStartBranch(
                  fieldsRepository,
                  scope?.worktreeId,
                )}
                preset={resolveEntryPreset(entry, fieldsRepository.id)}
                disabled={busy || kind !== "new-worktree"}
                bind:path={newPath}
                bind:mode={branchMode}
                bind:branch
                bind:base
                bind:startBranch
              />{/key}
          </fieldset>
        {/if}
        {#if createdTree && kind === "worktree" && worktreeId === createdTree.id}
          <p role="status" class="text-sm text-primary">
            {m.s3_worktree_already_created_hint()}
          </p>
        {/if}
        {#if workspaceEnabled && intent === "worktree"}
          <div class="flex items-center gap-2">
            <Checkbox id="worktree-with-session" bind:checked={withSession} />
            <Label for="worktree-with-session"
              >{m.s3_start_session_after_create()}</Label
            >
          </div>
        {/if}
      </div>
      {#if !treeOnly}
        <div
          class="min-w-0 space-y-3 border-t py-3 md:space-y-4 md:border-t-0 md:border-l md:bg-rail md:p-4 lg:px-6"
        >
          {#if providers.LaunchPicker}
            <providers.LaunchPicker
              {launchConfigs}
              bind:source
              bind:configId
              bind:command
              bind:args
              {invalidArgs}
              {lastLaunch}
              bind:startSide
              disabled={busy}
              onchoose={onlaunchchoose}
            />
          {:else}
            <div class="space-y-2">
              <CustomCommandField
                bind:command
                showLabel
                disabled={busy}
                oninput={() => {
                  source = "custom";
                  onlaunchchoose();
                }}
              />
              {#if lastLaunch.startsWith("config:") && source === "unset"}
                <p role="status" class="text-sm text-muted-foreground">
                  {featureEnabled("launch")
                    ? m.s3_launch_ui_unavailable_reselect()
                    : m.s3_launch_feature_disabled_reselect()}
                </p>
                <Button
                  type="button"
                  variant="outline"
                  onclick={() => {
                    source = "custom";
                    onlaunchchoose();
                  }}
                >
                  {m.s3_use_custom_command()}
                </Button>
              {/if}
            </div>
          {/if}
          <FirstMessageFields
            repositoryName={instructionRepository?.name}
            {hasInstruction}
            bind:useInstruction
            {message}
            AttachmentInput={providers.FirstMessageAttachments?.Input}
            chat={startsOnChat}
            disabled={busy}
          />
          {#if split}<SplitDirectionChoice bind:direction />{/if}
          {@render nameField?.()}
        </div>
      {/if}
    </div>
    {#if error}<p role="alert" class="text-sm text-destructive">
        {error}
      </p>{/if}
    {#if onopencreated}
      <p class="flex flex-wrap items-center gap-2 text-sm" role="status">
        {m.s3_session_created_continue_there()}
        <Button
          type="button"
          size="sm"
          variant="outline"
          onclick={onopencreated}>{m.s3_qs_enter_session()}</Button
        >
      </p>
    {/if}
    {#if missingConnector && providers.ConnectorInstallHint}
      <providers.ConnectorInstallHint connector={missingConnector}>
        {#snippet actions()}<Button
            type="button"
            size="sm"
            variant="outline"
            disabled={busy}
            onclick={onterminalcreate}
            >{m.s3_start_in_terminal_instead()}</Button
          >{/snippet}
      </providers.ConnectorInstallHint>
    {/if}
    <div class="flex flex-wrap items-center gap-3">
      {#if intent === "session" && kind === "new-worktree" && !split}
        <Button
          type="button"
          variant="outline"
          disabled={busy || !targetReady}
          onclick={() => oncreate(true)}
          >{busy && creatingTreeOnly
            ? m.s3_submit_creating()
            : m.s3_create_worktree_only()}</Button
        >
      {/if}
      <p
        id="session-summary"
        class="min-w-0 flex-1 basis-40 text-xs wrap-anywhere text-muted-foreground"
      >
        {summary}
      </p>
      <div class="ml-auto flex flex-wrap justify-end gap-2">
        <Button type="button" variant="ghost" disabled={busy} onclick={onclose}
          >{m.s3_cancel()}</Button
        >
        <Button
          type="submit"
          aria-describedby="session-summary"
          disabled={busy ||
            !!onopencreated ||
            !targetReady ||
            (!treeOnly && !sessionReady)}
          >{formatSubmitButtonLabel(
            busy && creatingTreeOnly === treeOnly,
            treeOnly,
            split,
          )}</Button
        >
      </div>
    </div>
  </fieldset>
</form>
