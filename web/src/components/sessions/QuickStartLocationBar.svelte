<script lang="ts">
  import { untrack } from "svelte";
  import IconBook2 from "~icons/tabler/book-2";
  import IconCirclePlus from "~icons/tabler/circle-plus";
  import IconFolder from "~icons/tabler/folder";
  import IconGitBranch from "~icons/tabler/git-branch";
  import * as Command from "$lib/components/ui/command";
  import * as Popover from "$lib/components/ui/popover";
  import {
    SegmentedControl,
    SegmentedControlItem,
  } from "$lib/components/ui/segmented-control";
  import { m } from "$lib/paraglide/messages.js";
  import { api } from "../../platform/api";
  import { featureAvailable } from "../../platform/feature-host.svelte";
  import { getFeatureContributions } from "../../features/context";
  import ChoiceDetails from "../shared/ChoiceDetails.svelte";
  import DirectoryInput from "../shared/DirectoryInput.svelte";
  import HostPlatformIcon from "../shared/HostPlatformIcon.svelte";
  import ChatSelect from "../chat/ChatSelect.svelte";
  import QuietTrigger from "../chat/QuietTrigger.svelte";
  import { hostCatalog, selectHostPath } from "../../hooks/shared/hosts.svelte";
  import BranchCommandList from "../workspace/BranchCommandList.svelte";
  import PinnedWorktreeMark from "../workspace/PinnedWorktreeMark.svelte";
  import { errorMessage } from "../../platform/error";
  import {
    directoryName,
    selectableWorktree,
    worktreeLabel,
  } from "../../domains/sessions/new-session-defaults";
  import { isWorktreePinned } from "../../domains/workspace/worktree-pins";
  import { worktreePins } from "../../domains/workspace/worktree-pins.svelte";
  import {
    QUICK_START_DIRECT,
    resolveQuickStartBranches,
    resolveQuickStartWorktree,
    type QuickStartBranches,
    type QuickStartTargetMode,
  } from "../../hooks/sessions/quick-start";
  import {
    BranchesSchema,
    type Repository,
    type Worktree,
  } from "../../contracts/schemas";

  let {
    compact = false,
    repositories,
    repository,
    direct = false,
    cwd = $bindable(""),
    recent = [],
    sending,
    targetModeChoice,
    worktreeChoice,
    baseChoice,
    uploadError,
    targetMode = $bindable<QuickStartTargetMode>("new"),
    selectedWorktree = $bindable<Worktree | undefined>(),
    branchData = $bindable<QuickStartBranches | undefined>(),
    branchError = $bindable<string | undefined>(),
    base = $bindable(""),
    onrepositorychange,
    onselectdirect,
    oncwdchange,
    ontargetmodechange,
    onselectworktree,
    onselectbranch,
  }: {
    compact?: boolean;
    repositories: readonly Repository[];
    repository?: Repository;
    direct?: boolean;
    cwd?: string;
    recent?: readonly string[];
    sending: boolean;
    targetModeChoice?: QuickStartTargetMode;
    worktreeChoice?: { repositoryId: string; worktreeId: string };
    baseChoice?: { repositoryId: string; name: string };
    uploadError: string;
    targetMode?: QuickStartTargetMode;
    selectedWorktree?: Worktree;
    branchData?: QuickStartBranches;
    branchError?: string;
    base?: string;
    onrepositorychange: (id: string) => void;
    onselectdirect: () => void;
    oncwdchange: (dir: string) => void;
    ontargetmodechange: (mode: QuickStartTargetMode) => void;
    onselectworktree: (worktreeId: string) => void;
    onselectbranch: (name: string) => void;
  } = $props();

  const providers = getFeatureContributions().creation;

  let branches = $state<{
    id: string;
    data?: QuickStartBranches;
    error?: string;
  }>();
  const repositoryId = $derived(direct ? undefined : repository?.id);
  $effect(() => {
    const id = repositoryId;
    if (!id || untrack(() => branches?.id) === id) return;
    branches = { id };
    const controller = new AbortController();
    api(
      `/repositories/${id}/branches`,
      BranchesSchema,
      "GET",
      undefined,
      controller.signal,
    )
      .then((data) => {
        if (branches?.id === id) branches = { id, data };
      })
      .catch((err: unknown) => {
        if (branches?.id === id && !controller.signal.aborted)
          branches = { id, error: errorMessage(err) };
      });
    return () => controller.abort();
  });

  const resolvedBranchData = $derived(
    branches?.id === repository?.id ? branches?.data : undefined,
  );
  const resolvedBranches = $derived(
    resolveQuickStartBranches(resolvedBranchData, repository?.id, baseChoice),
  );
  const localBranches = $derived(resolvedBranches.localBranches);
  const remoteBranches = $derived(resolvedBranches.remoteBranches);
  const baseName = $derived(resolvedBranches.baseName);
  const resolvedWorktree = $derived(
    resolveQuickStartWorktree(repository, worktreeChoice, worktreePins.value),
  );
  const worktrees = $derived(resolvedWorktree.worktrees);
  const defaultWorktree = $derived(resolvedWorktree.defaultWorktree);
  const resolvedSelectedWorktree = $derived(resolvedWorktree.selectedWorktree);
  const resolvedTargetMode = $derived<QuickStartTargetMode>(
    direct
      ? "direct"
      : targetModeChoice === "existing" && resolvedSelectedWorktree
        ? "existing"
        : "new",
  );
  const trimmedCwd = $derived(cwd.trim());
  const branchLoading = $derived(!resolvedBranchData && !branches?.error);
  const branchFailed = $derived(!!branches?.error);

  $effect.pre(() => {
    targetMode = resolvedTargetMode;
    selectedWorktree = resolvedSelectedWorktree;
    branchData = resolvedBranchData;
    branchError = branches?.id === repository?.id ? branches?.error : undefined;
    base = resolvedBranches.base;
  });

  let basePickerOpen = $state(false);
  let baseSearch = $state("");
  let worktreeSearch = $state("");
  const baseBranchesCount = $derived(
    localBranches.length + remoteBranches.length,
  );
  const usableRepository = (repo: Repository) =>
    repo.availability === "available";

  function setBasePickerOpen(next: boolean) {
    basePickerOpen = next;
    if (!next) {
      baseSearch = "";
      worktreeSearch = "";
    }
  }
</script>

<div
  class={[
    "-my-1 flex min-w-0 flex-nowrap items-center gap-0.5 overflow-x-auto px-1 py-1 [scrollbar-width:none]",
    compact && "composer-mobile:hidden",
  ]}
  role="toolbar"
  aria-label={m.s3_qs_repo_and_branch_label()}
>
  {#if hostCatalog.multiHost}
    <ChatSelect
      labeled
      name={m.host_target_label()}
      value={hostCatalog.activeId}
      choices={hostCatalog.hosts.map((host) => ({
        value: host.id,
        name: host.name,
        reason: host.online ? undefined : m.host_status_offline(),
      }))}
      disabled={sending}
      onchange={(next) => {
        if (next && next !== hostCatalog.activeId) selectHostPath(next, "/");
      }}
    >
      {#snippet choiceIcon(value)}
        {@const item = hostCatalog.hostById(value)}
        <HostPlatformIcon
          platform={item?.platform}
          distro={item?.distro}
          name={item?.name}
          size="sm"
        />
      {/snippet}
    </ChatSelect>
  {/if}
  <ChatSelect
    labeled
    name={m.s3_repository_label()}
    value={direct ? QUICK_START_DIRECT : (repository?.id ?? "")}
    choices={[
      ...repositories.map((repo) => ({
        value: repo.id,
        name: repo.name,
        reason: usableRepository(repo)
          ? undefined
          : repo.error || m.s3_repo_currently_unavailable(),
      })),
      {
        value: QUICK_START_DIRECT,
        name: m.s3_qs_direct_directory(),
      },
    ]}
    disabled={sending}
    onchange={(next) => {
      if (next === QUICK_START_DIRECT) onselectdirect();
      else onrepositorychange(next);
    }}
  >
    {#snippet choiceIcon(value)}
      {#if value === QUICK_START_DIRECT}
        <IconFolder aria-hidden="true" />
      {:else}
        <IconBook2 aria-hidden="true" />
      {/if}
    {/snippet}
  </ChatSelect>
  {#if direct}
    <Popover.Root bind:open={() => basePickerOpen, setBasePickerOpen}>
      <Popover.Trigger disabled={sending}>
        {#snippet child({ props })}
          <QuietTrigger
            {props}
            label={trimmedCwd
              ? m.s3_qs_directory_value({ dir: trimmedCwd })
              : m.s3_qs_select_directory()}
            title={trimmedCwd || m.s3_qs_select_directory()}
            text={trimmedCwd
              ? directoryName(trimmedCwd)
              : m.s3_qs_select_directory()}
          >
            {#snippet icon()}<IconFolder aria-hidden="true" />{/snippet}
          </QuietTrigger>
        {/snippet}
      </Popover.Trigger>
      <Popover.Content
        align="start"
        class="max-h-(--bits-popover-content-available-height) w-72 max-w-(--bits-popover-content-available-width) gap-0 overflow-hidden p-0 [&>[data-slot=command]]:min-h-0"
      >
        <form
          class="shrink-0 border-b p-2"
          onsubmit={(event) => {
            event.preventDefault();
            oncwdchange(cwd);
            setBasePickerOpen(false);
          }}
        >
          <DirectoryInput
            bind:value={
              () => cwd,
              (next) => {
                cwd = next;
                oncwdchange(next);
              }
            }
            placeholder={m.s3_qs_directory_placeholder()}
            Picker={featureAvailable("files.upload")
              ? providers.DirectoryPicker
              : undefined}
          />
        </form>
        {#if recent.length}
          <Command.Root
            label={m.s8_loc_recent_dirs()}
            class="h-auto min-w-0"
            disableInitialScroll
          >
            <Command.List
              aria-label={m.s8_loc_recent_dirs()}
              class="max-h-[min(14rem,50dvh)] p-1"
            >
              <Command.Group heading={m.s8_loc_recent_dirs()} value="recent">
                {#each recent as dir (dir)}
                  <Command.Item
                    value={dir}
                    keywords={[dir]}
                    disabled={sending}
                    data-checked={trimmedCwd === dir}
                    onSelect={() => {
                      cwd = dir;
                      oncwdchange(dir);
                      setBasePickerOpen(false);
                    }}
                  >
                    <IconFolder
                      class="text-muted-foreground"
                      aria-hidden="true"
                    />
                    <ChoiceDetails
                      primary={directoryName(dir)}
                      secondary={dir}
                    />
                  </Command.Item>
                {/each}
              </Command.Group>
            </Command.List>
          </Command.Root>
        {/if}
      </Popover.Content>
    </Popover.Root>
  {:else}
    <Popover.Root bind:open={() => basePickerOpen, setBasePickerOpen}>
      <Popover.Trigger
        disabled={sending || (!baseBranchesCount && !defaultWorktree)}
      >
        {#snippet child({ props })}
          {@const treeLabel = selectedWorktree
            ? worktreeLabel(selectedWorktree)
            : ""}
          <QuietTrigger
            {props}
            label={targetMode === "existing"
              ? m.s3_qs_worktree_value({ label: treeLabel })
              : m.s3_qs_base_branch_value({ branch: baseName })}
            title={targetMode === "existing"
              ? selectedWorktree
                ? m.s3_qs_worktree_title_full({
                    label: treeLabel,
                    path: selectedWorktree.path,
                  })
                : m.s3_worktree_label()
              : baseName
                ? m.s3_qs_base_branch_title_full({ branch: baseName })
                : m.s3_base_branch_label()}
            text={targetMode === "existing" ? treeLabel : baseName}
          >
            {#snippet icon()}{#if targetMode === "existing"}<IconGitBranch
                  aria-hidden="true"
                />{:else}<IconCirclePlus aria-hidden="true" />{/if}{/snippet}
          </QuietTrigger>
        {/snippet}
      </Popover.Trigger>
      <Popover.Content
        align="start"
        class="max-h-(--bits-popover-content-available-height) w-72 max-w-(--bits-popover-content-available-width) gap-0 overflow-hidden p-0 [&>[data-slot=command]]:min-h-0"
      >
        <div class="shrink-0 border-b px-2 py-1.5">
          <SegmentedControl
            size="form"
            value={targetMode}
            onValueChange={(next) => {
              if (next === "new") ontargetmodechange("new");
              else if (next === "existing" && defaultWorktree)
                ontargetmodechange("existing");
            }}
            aria-label={m.s3_qs_worktree_mode_label()}
            class="w-full"
            wrap
          >
            <SegmentedControlItem value="new" disabled={sending}
              >{m.s3_qs_new_worktree_tab()}</SegmentedControlItem
            >
            <SegmentedControlItem
              value="existing"
              disabled={sending || !defaultWorktree}
              >{m.s3_qs_existing_worktree_tab()}</SegmentedControlItem
            >
          </SegmentedControl>
        </div>
        {#if targetMode === "existing"}
          <Command.Root
            label={m.s3_worktree_label()}
            class="h-auto min-w-0"
            filter={(value, query, keywords) =>
              [value, ...(keywords ?? [])].some((item) =>
                item.toLowerCase().includes(query.trim().toLowerCase()),
              )
                ? 1
                : 0}
            disableInitialScroll
          >
            <Command.Input
              bind:value={worktreeSearch}
              placeholder={m.s3_search_worktrees_placeholder()}
              aria-label={m.s3_search_worktrees_label()}
              autocomplete="off"
              autocapitalize="off"
              autocorrect="off"
              spellcheck={false}
            />
            <Command.List
              aria-label={m.s3_worktree_list_label()}
              class="max-h-[min(14rem,50dvh)] p-1"
            >
              <Command.Empty>{m.s3_no_matching_worktrees()}</Command.Empty>
              {#each worktrees as tree (tree.id)}
                {@const label = worktreeLabel(tree)}
                {@const usable = selectableWorktree(tree)}
                <Command.Item
                  value={tree.id}
                  keywords={[label, tree.path]}
                  disabled={sending || !usable}
                  data-checked={selectedWorktree?.id === tree.id}
                  onSelect={() => {
                    onselectworktree(tree.id);
                    setBasePickerOpen(false);
                  }}
                >
                  <IconGitBranch
                    class="text-muted-foreground"
                    aria-hidden="true"
                  />
                  <ChoiceDetails
                    primary={label}
                    secondary={usable
                      ? tree.path
                      : tree.error || m.s3_worktree_unavailable()}
                  />
                  {#if repository && isWorktreePinned(worktreePins.value, repository.id, tree.id)}<PinnedWorktreeMark
                      srLabel
                    />{/if}
                </Command.Item>
              {/each}
            </Command.List>
          </Command.Root>
        {:else}
          <BranchCommandList
            label={m.s3_base_branch_label()}
            branches={localBranches}
            {remoteBranches}
            selected={baseName}
            loading={branchLoading}
            failed={branchFailed}
            disabled={sending}
            bind:search={baseSearch}
            onselect={(name) => {
              onselectbranch(name);
              setBasePickerOpen(false);
            }}
          />
        {/if}
      </Popover.Content>
    </Popover.Root>
  {/if}
</div>

{#if uploadError}<p role="alert" class="px-1 text-sm text-destructive">
    {uploadError}
  </p>{/if}
