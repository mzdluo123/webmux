<script lang="ts">
  import { tick } from "svelte";
  import { m } from "$lib/paraglide/messages.js";
  import type {
    ChatAttachment,
    ChatPermissionMode as PermissionMode,
    CreateSessionFailure,
    Repository,
    SessionView,
    Worktree,
  } from "../../contracts/schemas";
  import { visibleLaunchConfigs } from "../../domains/settings/launch-configs";
  import { sessionProfile } from "../../domains/sessions/session-runtime";
  import {
    usesArtifactDir,
    usesWebmuxBrief,
  } from "../../domains/settings/quick-commands";
  import {
    loadQuickStartFeatures,
    type QuickStartFeatures,
  } from "../../features/quick-start";
  import { openStartedSession } from "../../hooks/sessions/open-started-session";
  import {
    executeQuickStart,
    pickDefault,
    quickStartCopy,
    quickStartMemory,
    quickStartSideKey,
    saveQuickStartDraftFromPage,
    type QuickStartBranches,
    type QuickStartTargetMode,
  } from "../../hooks/sessions/quick-start";
  import { useQuickStartAgentOptions } from "../../hooks/sessions/quick-start-agent-options.svelte";
  import { enterSendIntent } from "../../hooks/shared/enter-send";
  import { allowAutomaticInputFocus } from "../../hooks/shared/input-focus";
  import { getShell, shellUi } from "../../hooks/shared/shell.svelte";
  import { useChatUpload } from "../../hooks/shared/upload.svelte";
  import { voicePreference } from "../../hooks/shared/voice-preference.svelte";
  import { insertAtSelection } from "../../lib/text-insertion";
  import { recentDirs, stored, uploadQuickStartFile } from "../../platform/api";
  import type { ConfigValue } from "../../platform/chat-api";
  import {
    anyFeatureCapabilityRevision,
    primaryFeatureAvailable,
  } from "../../platform/feature-host.svelte";
  import ChatUploadButton from "../chat/ChatUploadButton.svelte";
  import ComposerCard from "../chat/ComposerCard.svelte";
  import FileDropZone from "../shared/FileDropZone.svelte";
  import QuickStartAccessories from "./QuickStartAccessories.svelte";
  import QuickStartAgentToolbar from "./QuickStartAgentToolbar.svelte";
  import QuickStartBanners from "./QuickStartBanners.svelte";
  import QuickStartHeader from "./QuickStartHeader.svelte";
  import QuickStartInitInstructionBar from "./QuickStartInitInstructionBar.svelte";
  import QuickStartLocationBar from "./QuickStartLocationBar.svelte";

  let features = $state.raw<QuickStartFeatures>({ errors: [] });
  const shell = getShell();

  const repositories = $derived(shell.repositories?.list ?? []);
  const allHybridConfigs = $derived(
    shell.launchConfigs?.state.status === "ready"
      ? shell.launchConfigs.state.configs.filter((config) => config.chat)
      : [],
  );
  const agents = $derived(
    shell.launchConfigs
      ? visibleLaunchConfigs(shell.launchConfigs.state).filter(
          (config) => config.chat,
        )
      : [],
  );
  const initialDraft = quickStartMemory.loadDraft();
  const remembered = quickStartMemory.choice();
  const recent = recentDirs();
  let repositoryChoice = $state(
    initialDraft.repositoryId ?? remembered?.repositoryId,
  );
  let agentChoice = $state(initialDraft.configId ?? remembered?.configId);
  const usableRepository = (repo: Repository) =>
    repo.availability === "available";
  const hasUsableRepository = $derived(repositories.some(usableRepository));
  const repository = $derived(
    pickDefault(repositories, repositoryChoice, usableRepository),
  );
  const agent = $derived(pickDefault(agents, agentChoice, () => true));

  const sideKey = $derived(quickStartSideKey(agent));
  let startSide = $derived<SessionView>(
    ["tui", "terminal"].includes(stored(sideKey)) ? "terminal" : "chat",
  );
  const chat = $derived(startSide === "chat");
  const acp = $derived(sessionProfile(agent, startSide).transport === "acp");
  let text = $state(initialDraft.text);
  let attachments = $state<ChatAttachment[]>(initialDraft.attachments ?? []);
  let permissionMode = $state<PermissionMode>(
    initialDraft.permissionMode ?? "auto",
  );
  let edits = $state<Record<string, Record<string, ConfigValue>>>(
    initialDraft.edits ?? {},
  );
  let baseChoice = $state<{ repositoryId: string; name: string } | undefined>(
    initialDraft.baseChoice,
  );
  let targetModeChoice = $state<QuickStartTargetMode | undefined>(
    initialDraft.targetMode ?? remembered?.targetMode,
  );
  const initialCwd = initialDraft.cwd ?? remembered?.cwd ?? recent[0];
  let cwdTouched = $state(Boolean(initialCwd));
  let directCwd = $state(initialCwd ?? "");
  const cwd = $derived(cwdTouched ? directCwd : shell.setup.value.cwd);
  const direct = $derived(
    targetModeChoice === "direct" ||
      (Boolean(shell.repositories?.settled) && !hasUsableRepository),
  );
  let worktreeChoice = $state<
    { repositoryId: string; worktreeId: string } | undefined
  >(initialDraft.worktreeChoice ?? remembered?.worktreeChoice);
  let instructionChoice = $state(initialDraft.instructionChoice);

  function persistDraft() {
    saveQuickStartDraftFromPage({
      text,
      attachments,
      repositoryChoice,
      cwd: direct ? cwd : undefined,
      agentChoice,
      targetModeChoice,
      baseChoice,
      worktreeChoice,
      permissionMode,
      edits,
      instructionChoice,
      remembered,
    });
  }
  $effect(() => {
    persistDraft();
  });

  const agentOptions = useQuickStartAgentOptions(
    () =>
      sessionProfile(agent, "chat").mode === "acp-chat" ? agent : undefined,
    () => repository,
    () => edits,
    () => direct,
  );
  function setOption(id: string, value: ConfigValue) {
    if (!agent) return;
    edits = { ...edits, [agent.id]: { ...edits[agent.id], [id]: value } };
    persistDraft();
  }

  let targetMode = $state<QuickStartTargetMode>("new");
  let selectedWorktree = $state<Worktree | undefined>();
  let branchData = $state<QuickStartBranches | undefined>();
  let branchError = $state<string | undefined>();
  let base = $state("");

  const launchSettled = $derived(
    shell.launchConfigs?.state.status === "ready" &&
      !shell.launchConfigs.state.agentToolsLoading,
  );
  const missing = $derived<"" | "agent" | "agent-uninstalled" | "repository">(
    launchSettled && !agents.length
      ? allHybridConfigs.length
        ? "agent-uninstalled"
        : "agent"
      : "",
  );
  const useInstruction = $derived(
    instructionChoice && instructionChoice.repositoryId === repository?.id
      ? instructionChoice.use
      : chat,
  );
  let sending = $state(false);
  let failure = $state<CreateSessionFailure>();
  let uploadError = $state("");
  const uploads = useChatUpload(
    uploadQuickStartFile,
    (message) => (uploadError = message),
    {
      get: () => attachments,
      set: (next) => {
        attachments = next;
        persistDraft();
      },
    },
  );
  const locked = $derived(sending || (acp && agentOptions.probing));
  const copy = $derived(quickStartCopy(direct, targetMode, chat));
  const hasTarget = $derived(
    direct
      ? cwd.trim() !== ""
      : targetMode === "existing"
        ? !!selectedWorktree
        : !!base,
  );
  const canSend = $derived(
    !failure?.sessionId &&
      !locked &&
      !uploads.progress &&
      (direct || !!repository) &&
      !!agent &&
      hasTarget &&
      text.trim() !== "",
  );

  let section = $state<HTMLElement | null>(null);
  let input = $state<HTMLTextAreaElement | null>(null);

  $effect(() => {
    const reason = shellUi.quickStartFocusReason;
    if (!reason) return;
    shellUi.consumeQuickStartFocus();
    if (
      reason === "auto" &&
      !(allowAutomaticInputFocus() && window.innerWidth >= 640)
    )
      return;
    void tick().then(() => {
      section?.scrollIntoView({ block: "nearest" });
      input?.focus();
    });
  });

  $effect(() => {
    anyFeatureCapabilityRevision();
    let disposed = false;
    void loadQuickStartFeatures().then((loaded) => {
      if (!disposed) features = loaded;
    });
    return () => {
      disposed = true;
    };
  });

  async function send() {
    if (!canSend || (!direct && !repository) || !agent) return;
    if (!direct && targetMode === "new" && !branchData) return;
    if (!direct && targetMode === "existing" && !selectedWorktree) return;
    sending = true;
    failure = undefined;
    const staged = uploads.take();
    try {
      failure = await executeQuickStart({
        repository: direct ? undefined : repository,
        cwd: direct ? cwd : undefined,
        agent,
        startSide,
        text,
        useInstruction,
        attachments: staged,
        options: agentOptions.options,
        permissionMode,
        targetMode: direct ? "direct" : targetMode,
        selectedWorktree,
        branchData,
        base,
        commitAttachments: (items) => uploads.commit(items),
        restoreAttachments: (items) => uploads.restore(items),
        onSuccess: (sessionId) => {
          return openStartedSession(sessionId, input, acp);
        },
      });
    } finally {
      sending = false;
      void shell.repositories?.refresh();
    }
  }

  async function insertTextAtCursor(snippet: string) {
    const result = insertAtSelection(
      text,
      input?.selectionStart ?? text.length,
      input?.selectionEnd ?? text.length,
      snippet,
    );
    text = result.text;
    persistDraft();
    await tick();
    input?.focus();
    input?.setSelectionRange(result.caret, result.caret);
  }

  function keydown(event: KeyboardEvent) {
    if (!enterSendIntent(event)) return;
    event.preventDefault();
    void send();
  }
</script>

{#snippet agentToolbar(compact = false)}
  {#if agent}
    <QuickStartAgentToolbar
      {compact}
      {agents}
      {agent}
      {startSide}
      {acp}
      {permissionMode}
      options={agentOptions.options}
      {locked}
      probing={agentOptions.probing}
      {sending}
      onagentchange={(id) => {
        agentChoice = id;
        persistDraft();
      }}
      onsidechange={(side) => {
        startSide = side;
      }}
      onmodechange={(mode) => {
        permissionMode = mode;
        persistDraft();
      }}
      onoptionchange={setOption}
    />
  {/if}
{/snippet}

<main class="flex min-h-0 flex-1 flex-col overflow-hidden">
  <!-- Files dropped anywhere below the header become attachments. -->
  <FileDropZone
    class="relative flex min-h-0 flex-1 flex-col overflow-y-auto"
    {uploads}
    blocked={sending}
    label={m.s1_drop_to_attach_message()}
  >
    <section
      bind:this={section}
      aria-label={m.s1_quick_start_heading()}
      class="grid w-full flex-1 shrink-0 grid-rows-[minmax(min-content,1fr)_auto_1fr] gap-4 py-4 sm:gap-6"
    >
      <QuickStartHeader subtitle={copy.subtitle} />

      <footer
        class="mx-auto flex min-h-0 w-full max-w-[46rem] flex-col gap-1.5 px-3 pb-safe-2 sm:px-4 sm:pb-6 [&>[data-chat-composer]]:shrink-0"
        data-quick-start-composer
      >
        <div
          class="min-h-0 space-y-1.5 overflow-y-auto overscroll-contain empty:hidden"
        >
          <QuickStartBanners
            {sending}
            {direct}
            agentName={agent?.name ?? ""}
            featureErrors={features.errors}
            connectorMissing={agentOptions.connectorMissing}
            task={text}
            {missing}
            {targetMode}
            {branchError}
            {repository}
            {failure}
            {shell}
          />
        </div>

        <ComposerCard
          bind:textarea={input}
          value={text}
          oninput={(event) => {
            text = event.currentTarget.value;
            persistDraft();
          }}
          placeholder={copy.placeholder}
          label={m.s1_task_description()}
          disabled={sending}
          {uploads}
          uploadsDisabled={sending}
          busy={Boolean(
            text || attachments.length > 0 || uploads.progress || sending,
          )}
          action={{
            kind: "send",
            label: m.s1_send(),
            disabled: !canSend,
            onclick: () => void send(),
          }}
          textareaProps={{ onkeydown: keydown }}
        >
          {#snippet location({ compact })}
            <QuickStartLocationBar
              {compact}
              {repositories}
              {repository}
              {direct}
              {recent}
              bind:cwd={
                () => cwd,
                (next) => {
                  cwdTouched = true;
                  directCwd = next;
                }
              }
              {sending}
              {targetModeChoice}
              {worktreeChoice}
              {baseChoice}
              {uploadError}
              bind:targetMode
              bind:selectedWorktree
              bind:branchData
              bind:branchError
              bind:base
              onrepositorychange={(id) => {
                repositoryChoice = id;
                if (targetModeChoice === "direct") targetModeChoice = undefined;
                instructionChoice = undefined;
                persistDraft();
              }}
              onselectdirect={() => {
                targetModeChoice = "direct";
                instructionChoice = undefined;
                persistDraft();
              }}
              oncwdchange={(next) => {
                cwdTouched = true;
                directCwd = next;
                persistDraft();
              }}
              ontargetmodechange={(next) => {
                if (targetModeChoice !== next) {
                  targetModeChoice = next;
                  persistDraft();
                }
              }}
              onselectworktree={(worktreeId) => {
                targetModeChoice = "existing";
                worktreeChoice = {
                  repositoryId: repository?.id ?? "",
                  worktreeId,
                };
                persistDraft();
              }}
              onselectbranch={(name) => {
                targetModeChoice = "new";
                baseChoice = { repositoryId: repository?.id ?? "", name };
                persistDraft();
              }}
            />
          {/snippet}
          {#snippet menu({ compact })}
            {#if !direct && repository?.initInstruction}
              <QuickStartInitInstructionBar
                {compact}
                {repository}
                {sending}
                {useInstruction}
                onchange={(next) => {
                  instructionChoice = repository
                    ? { repositoryId: repository.id, use: next }
                    : undefined;
                  persistDraft();
                }}
              />
            {/if}
          {/snippet}
          {#snippet hints()}
            {#if usesArtifactDir(text)}
              <p class="px-1 pt-1 text-xs text-muted-foreground">
                {m.s1_hint_artifact_dir({ token: "{{dir}}" })}
              </p>
            {/if}
            {#if usesWebmuxBrief(text)}
              <p class="px-1 pt-1 text-xs text-muted-foreground">
                {m.s1_hint_webmux_brief({ token: "{{webmux}}" })}
              </p>
            {/if}
          {/snippet}
          {#snippet leading()}
            <ChatUploadButton {uploads} disabled={sending} />
            <span class="contents" inert={sending}>
              {@render agentToolbar(true)}
            </span>
          {/snippet}
          {#snippet accessories({ size, variant })}
            <QuickStartAccessories
              {features}
              voice={primaryFeatureAvailable("voice.recognize") &&
                voicePreference.enabled}
              {sending}
              {size}
              {variant}
              oninsert={(text) => void insertTextAtCursor(text)}
              onerror={(message) => (uploadError = message)}
              run={(command) => void insertTextAtCursor(command.command)}
              onfocus={() => input?.focus()}
            />
          {/snippet}
          {#snippet below()}
            {@render agentToolbar(false)}
          {/snippet}
        </ComposerCard>
      </footer>
    </section>
  </FileDropZone>
</main>
