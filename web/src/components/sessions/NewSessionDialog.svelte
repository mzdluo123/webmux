<script lang="ts">
  import {
    projectTarget,
    sameProject,
    projectRepositories,
    contextProject,
    scopeForProject,
    type ProjectSelection,
  } from "../../domains/sessions/project-selection";
  import { errorMessage } from "../../platform/error";
  import { m } from "$lib/paraglide/messages.js";
  import { untrack } from "svelte";
  import { recentDirs, stored } from "../../platform/api";
  import { launchArguments } from "../../hooks/sessions/launch-arguments.svelte";
  import { useFirstMessage } from "../../hooks/sessions/first-message.svelte";
  import SessionNameField from "./SessionNameField.svelte";
  import { useCreatedSession } from "../../hooks/sessions/created-session.svelte";
  import type { NewSessionDialogProps } from "./new-session-dialog-props";
  import {
    featureAvailable,
    featureEnabled,
  } from "../../platform/feature-host.svelte";
  import { getFeatureContributions } from "../../features/context";
  import { visibleLaunchConfigs } from "../../domains/settings/launch-configs";
  import {
    isCommandReady,
    isLocationTargetReady,
    resolveFallbackAfterWorktreeRemoved,
    resolveInitialLaunch,
    resolveInitialTarget,
    resolveInstructionRepository,
    initialSessionView,
    submitNewSessionRequest,
    validateNewSessionSubmit,
    type LaunchSource,
  } from "../../domains/sessions/new-session-defaults";
  import { entryDir, entryPrompt } from "../../domains/sessions/launch-entry";
  import {
    sessionConflict,
    isDirectoryNotFoundError,
  } from "../../domains/sessions/session-conflict";
  import type {
    AgentConnector,
    SessionView,
    Worktree,
  } from "../../contracts/schemas";
  import NewSessionRecoveryDialogs from "./NewSessionRecoveryDialogs.svelte";
  import NewSessionForm from "./NewSessionForm.svelte";
  import ProjectSessionSteps from "./ProjectSessionSteps.svelte";
  import { ResponsiveDialog } from "$lib/components/ui/responsive-dialog";
  import type { SplitDirection } from "../../domains/terminal/terminal-layout";

  let {
    launchConfigs,
    defaultCwd,
    repositories: hostRepositories = [],
    entry,
    scope,
    selectedRepositoryId = "",
    intent = "session",
    split = false,
    baseUrl = null,
    targetHostId,
    hostHeader,
    oncreated,
    onchange,
    onworktreecreated,
    onworktreeremoved,
    onclose,
  }: NewSessionDialogProps = $props();
  const providers = getFeatureContributions().creation;
  let projectSelection = $state.raw<ProjectSelection | null>(null);
  const repositories = $derived(
    projectRepositories(hostRepositories, projectSelection),
  );
  const projectEnabled = $derived(
    featureAvailable("workspace.projects") && !!providers.ProjectPicker,
  );
  const projectRestricted = $derived(!!scope || intent === "worktree");
  const projectWizard = $derived(projectEnabled && !projectRestricted);
  let choosingProject = $state(
    untrack(
      () =>
        projectWizard &&
        !entry &&
        !hostRepositories.some((r) => r.id === selectedRepositoryId),
    ),
  );
  let projectPicker = $state<{
    back: () => boolean;
    showProjects: () => void;
  }>();

  const workspaceEnabled = $derived(
    featureAvailable("workspace.manage") && !!providers.LocationPicker,
  );
  const launchEnabled = featureEnabled("launch") && !!providers.LaunchPicker;
  const chatEnabled = $derived(
    featureAvailable("chat.acp") && !!providers.LaunchStartSideFields,
  );
  const filesEnabled = $derived(
    featureAvailable("files.upload") && !!providers.DirectoryPicker,
  );
  const recent = recentDirs();
  const initial = untrack(() =>
    resolveInitialTarget({
      workspaceAvailable: workspaceEnabled || projectEnabled,
      entry,
      scope,
      selectedRepositoryId: scope?.repositoryId ?? selectedRepositoryId,
      repositories,
      recent,
      defaultCwd,
    }),
  );
  const preferredRepositoryId = initial.repositoryId;
  // A split keeps the pane's workspace while its directory is unchanged.
  const entryDirectory = untrack(() =>
    entryDir(entry, workspaceEnabled || projectEnabled),
  );
  let kind = $state(initial.kind);
  let cwd = $state(initial.cwd);
  let repositoryId = $state(initial.repositoryId);
  let worktreeId = $state(initial.worktreeId);
  let withSession = $state(untrack(() => intent === "session"));
  let direction = $state<SplitDirection>("horizontal");
  const treeOnly = $derived(
    workspaceEnabled && intent === "worktree" && !withSession,
  );

  const lastLaunch = stored("lastLaunch");
  const startsCustom =
    lastLaunch === "custom" ||
    (!launchEnabled && !lastLaunch.startsWith("config:"));
  let source = $state<LaunchSource>(startsCustom ? "custom" : "unset");
  let configId = $state("");
  // Defaults apply once, and never after the user picked a source.
  let launchResolved = lastLaunch === "custom";
  let launchTouched = false;
  // A remembered command belongs to the remembered launch method: starting on
  // a config or an unresolved choice must not prefill it when the user later
  // switches to a custom command.
  let command = $state(startsCustom ? stored("customCommand") : "");
  let name = $state("");
  let error = $state("");
  const created = untrack(() =>
    useCreatedSession({
      baseUrl,
      targetHostId,
      oncreated: () =>
        oncreated && ((session) => oncreated(session, direction)),
      onerror: (err) => (error = errorMessage(err)),
    }),
  );
  // Starting on the chat view failed: its connector is not installed.
  let missingConnector = $state.raw<AgentConnector>();
  let busy = $state(false);
  let mkdirOpen = $state(false);
  // Avoid initializing an unused portal on every open; keep it mounted after
  // first use so closing animations and focus restoration run.
  let mkdirMounted = $state(false);

  const configs = $derived(
    launchEnabled ? visibleLaunchConfigs(launchConfigs) : [],
  );
  const launchSettled = $derived(
    launchConfigs.status !== "loading" &&
      !(launchConfigs.status === "ready" && launchConfigs.agentToolsLoading),
  );
  const chosenConfig = $derived(
    source === "config" ? configs.find((c) => c.id === configId) : undefined,
  );
  let startSide = $derived<SessionView>(
    initialSessionView(configId, chosenConfig?.ternChat),
  );
  $effect(() => {
    if (!launchResolved && !launchTouched) {
      const resolved = resolveInitialLaunch(
        lastLaunch,
        launchConfigs,
        launchEnabled,
      );
      if (resolved) {
        launchResolved = true;
        source = resolved.source;
        configId = resolved.configId;
      }
    }
    // Never silently replace a config deleted while the dialog is open.
    if (launchSettled && source === "config" && !chosenConfig) source = "unset";
    if (!chatEnabled && chosenConfig?.chat) source = "unset";
  });
  const repository = $derived(repositories.find((r) => r.id === repositoryId));
  const currentProject = $derived(
    projectEnabled
      ? (projectSelection?.project ??
          contextProject(repository, entryDirectory?.cwd))
      : undefined,
  );
  const projectScope = $derived(scopeForProject(scope, currentProject));
  function changeProject() {
    choosingProject = true;
    projectPicker?.showProjects();
  }
  function selectedProject(selection: ProjectSelection) {
    if (
      !sameProject(selection.project, currentProject) ||
      (selection.openedPath &&
        projectTarget(selection).worktreeId !== worktreeId)
    ) {
      projectSelection = selection;
      ({ kind, cwd, repositoryId, worktreeId } = projectTarget(selection));
      newPath = branch = base = startBranch = fieldsRepositoryId = "";
      branchMode = "new";
      createdTree = null;
      instructionChoice = undefined;
    }
    choosingProject = false;
    error = "";
    onchange();
  }
  function back() {
    if (choosingProject) return projectPicker?.back() ?? false;
    if (projectWizard) {
      changeProject();
      return true;
    }
    return false;
  }
  const instructionRepository = $derived(
    resolveInstructionRepository(
      kind,
      cwd,
      projectSelection ? null : entryDirectory,
      repositories,
      repository,
    ),
  );
  const hasInstruction = $derived(!!instructionRepository?.initInstruction);
  const startsOnChat = $derived(
    chatEnabled && !!chosenConfig?.chat && startSide === "chat",
  );
  let instructionChoice = $state<boolean | undefined>();
  const useInstruction = $derived(instructionChoice ?? startsOnChat);
  const message = untrack(() =>
    useFirstMessage({
      prompt: entryPrompt(entry, workspaceEnabled),
      createUploads: providers.FirstMessageAttachments?.createUploads,
      baseUrl,
      agent: () => !!chosenConfig?.chatSupport.agent,
    }),
  );
  const extra = launchArguments(() =>
    chosenConfig?.chatSupport.agent ? configId : undefined,
  );
  const commandReady = $derived(
    extra.argv !== null && isCommandReady(source, chosenConfig, command),
  );
  const desktop =
    typeof window !== "undefined" && matchMedia("(min-width: 640px)").matches;

  let newPath = $state("");
  let branchMode = $state<"new" | "existing">("new");
  let branch = $state("");
  let base = $state("");
  let startBranch = $state("");
  let worktreeFields = $state<{ isReady: () => boolean }>();
  let fieldsRepositoryId = $state(
    initial.kind === "new-worktree" ? initial.repositoryId : "",
  );
  const fieldsRepository = $derived(
    repositories.find((r) => r.id === fieldsRepositoryId),
  );
  // The branch fields keep the last repository a new worktree was chosen in.
  function syncFieldsRepository() {
    if (kind === "new-worktree") fieldsRepositoryId = repositoryId;
  }
  let createdTree = $state<Worktree | null>(null);
  const worktree = $derived(
    createdTree?.id === worktreeId
      ? createdTree
      : repository?.worktrees.find((w) => w.id === worktreeId),
  );
  let removing = $state<Worktree | null>(null);
  function removed(tree: Worktree) {
    onworktreeremoved?.(tree);
    if (createdTree?.id === tree.id) createdTree = null;
    ({ kind, worktreeId } = resolveFallbackAfterWorktreeRemoved(
      repositories,
      kind,
      worktreeId,
      tree,
      projectEnabled ? projectScope : undefined,
    ));
  }
  const targetReady = $derived(
    currentProject?.availability !== "unavailable" &&
      (!currentProject?.repositoryId || workspaceEnabled) &&
      isLocationTargetReady(
        treeOnly && kind !== "new-worktree",
        kind,
        cwd,
        worktree,
        repository,
        worktreeFields?.isReady() ?? false,
      ),
  );
  // A worktree made on the way becomes the chosen location.
  function adoptTree(tree: Worktree) {
    createdTree = tree;
    repositoryId = tree.repositoryId;
    worktreeId = tree.id;
    kind = "worktree";
    onworktreecreated(tree);
    onchange();
  }

  let creatingTreeOnly = $state(false);
  async function create(makeDirectory = false, onlyTree = treeOnly) {
    if (busy || created.openLeftover || !targetReady) return;
    if (!onlyTree && (message.problem || message.uploads?.progress)) return;
    const validationError = validateNewSessionSubmit(
      onlyTree,
      kind,
      commandReady,
    );
    if (validationError) {
      error = validationError;
      return;
    }
    busy = true;
    creatingTreeOnly = onlyTree;
    error = "";
    missingConnector = undefined;
    try {
      const outcome = await submitNewSessionRequest({
        onlyTree,
        kind,
        repositoryId,
        worktreeId,
        newPath,
        branchMode,
        branch,
        base,
        cwd,
        entryDirectory: projectSelection ? null : entryDirectory,
        prompt: message.prompt,
        attachments: message.uploads?.attachments,
        hasInstruction,
        useInstruction,
        chosenConfig,
        configArgs: extra.argv ?? undefined,
        name,
        startSide: chatEnabled ? startSide : "terminal",
        source,
        command,
        makeDirectory: filesEnabled && makeDirectory,
        recent,
        adoptTree,
        baseUrl,
      });
      if (outcome.kind === "tree") {
        onclose();
        return;
      }
      created.enter(outcome.session);
    } catch (err) {
      created.failed(err);
      if (kind !== "directory") onchange();
      const conflict = sessionConflict(err);
      if (
        filesEnabled &&
        kind === "directory" &&
        !makeDirectory &&
        isDirectoryNotFoundError(err)
      ) {
        mkdirMounted = true;
        mkdirOpen = true;
      } else if (conflict?.reason === "connector_missing" && conflict.connector)
        missingConnector = conflict.connector;
      else error = errorMessage(err);
    } finally {
      busy = false;
    }
  }
</script>

{#snippet nameField()}
  <SessionNameField bind:name disabled={busy} />
{/snippet}

<ResponsiveDialog
  title={treeOnly ? m.s3_new_worktree_title() : m.s3_new_session_title()}
  description={treeOnly
    ? m.s3_new_worktree_desc()
    : choosingProject
      ? m.s3_new_session_project_desc()
      : m.s3_new_session_default_desc()}
  class={projectWizard
    ? "h-[min(90dvh,36rem)] sm:max-w-[min(56rem,calc(100%-2rem))]"
    : treeOnly
      ? "sm:max-w-2xl"
      : "sm:max-w-[min(56rem,calc(100%-2rem))]"}
  actions={desktop && !choosingProject && !treeOnly ? nameField : undefined}
  drawerFullScreen={projectWizard}
  pinDrawerHeader
  {busy}
  {onclose}
  onback={back}
>
  {#if hostHeader}<div class="mb-4">{@render hostHeader()}</div>{/if}
  <ProjectSessionSteps
    bind:this={projectPicker}
    enabled={projectEnabled}
    choosing={choosingProject}
    Picker={providers.ProjectPicker}
    {defaultCwd}
    {recent}
    onselect={selectedProject}
  >
    <NewSessionForm
      {providers}
      {repositories}
      scope={projectScope}
      project={currentProject}
      onprojectchange={projectRestricted ? undefined : changeProject}
      {recent}
      {preferredRepositoryId}
      {createdTree}
      onremove={(tree) => (removing = tree)}
      bind:kind={() => kind, (next) => ((kind = next), syncFieldsRepository())}
      bind:cwd
      bind:repositoryId={
        () => repositoryId,
        (next) => ((repositoryId = next), syncFieldsRepository())
      }
      bind:worktreeId
      {busy}
      {fieldsRepository}
      bind:worktreeFields
      {entry}
      bind:newPath
      bind:branchMode
      bind:branch
      bind:base
      bind:startBranch
      {workspaceEnabled}
      {intent}
      bind:withSession
      {treeOnly}
      {launchConfigs}
      bind:source
      bind:configId
      bind:command
      bind:args={extra.text}
      invalidArgs={extra.argv === null}
      bind:startSide
      onlaunchchoose={() => (launchTouched = true)}
      {lastLaunch}
      {instructionRepository}
      {hasInstruction}
      bind:useInstruction={
        () => useInstruction, (next) => (instructionChoice = next)
      }
      {message}
      {startsOnChat}
      {split}
      bind:direction
      nameField={desktop ? undefined : nameField}
      {creatingTreeOnly}
      {error}
      onopencreated={created.openLeftover}
      {missingConnector}
      {targetReady}
      {commandReady}
      oncreate={(onlyTree) => void create(false, onlyTree)}
      onterminalcreate={() => {
        startSide = "terminal";
        void create();
      }}
      {onclose}
    />
  </ProjectSessionSteps>
</ResponsiveDialog>

<NewSessionRecoveryDialogs
  {workspaceEnabled}
  {filesEnabled}
  {removing}
  {onchange}
  onremoved={removed}
  onremovalclose={() => (removing = null)}
  bind:mkdirOpen
  {mkdirMounted}
  {cwd}
  onmkdir={() => void create(true)}
/>
