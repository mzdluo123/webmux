<script lang="ts">
  import { onMount, tick, untrack, type Snippet } from "svelte";
  import { buildSettingsHref } from "../../platform/host-path";
  import { navigate } from "../../platform/api";
  import { useSessionStreams } from "../../hooks/terminal/session-streams.svelte";
  import { allowsTerminalInput } from "../../domains/sessions/session-runtime";
  import {
    createSessionUploadHandlers,
    useSessionTerminalChrome,
  } from "../../hooks/terminal/session-terminal-chrome.svelte";
  import { availableTerminalFeatures } from "../../features/terminal";
  import type { QuickCommand } from "../../contracts/schemas";
  import type CodePanelComponent from "../code/CodePanel.svelte";
  import SessionTerminalDialogs from "./SessionTerminalDialogs.svelte";
  import SessionTerminalStage from "./SessionTerminalStage.svelte";
  import type { SessionTerminalProps } from "./session-terminal-props";
  import { getDock } from "../shared/dock-context";
  import {
    deriveChatUploadUnavailable,
    deriveQuickUnavailable,
    deriveSendUnavailable,
  } from "../../domains/terminal/session-terminal-io";
  import { createSessionTerminalInput } from "../../hooks/terminal/session-terminal-input.svelte";
  import { m } from "$lib/paraglide/messages.js";
  import { primaryFeatureAvailable } from "../../platform/feature-host.svelte";

  let {
    id,
    features: initialFeatures,
    drafts,
    onUploadNotice,
    reopen,
    visible,
    active,
    cacheTier = "active",
    panels,
    referenceTarget,
    dockSessionName,
    dockSessionNumber,
    desktop,
    onactivate,
    keyboardDismissed,
    keyboardVisibility,
    viewportHeight,
    oninfo,
    onremoved,
    onarchived,
    onleave,
    showForwards,
    feedSession,
    initialSeed,
    subscribeRemoved,
    documentScroll = false,
    onscrollstate,
  }: SessionTerminalProps = $props();
  // The page keys the contribution snapshot, including explicit load retries.
  const features = untrack(() => initialFeatures);
  const availableFeatures = $derived(availableTerminalFeatures(features));
  const chatAvailable = $derived(!!availableFeatures.chat);
  const draft = untrack(() => drafts.get(id));
  const leave = () => (onleave ? onleave() : navigate("/"));
  const voiceEnabled = $derived(
    !!features.voice &&
      primaryFeatureAvailable("voice.recognize") &&
      features.voice.voicePreference.enabled,
  );
  let stage = $state<SessionTerminalStage>();
  let container = $state<HTMLDivElement>();
  let error = $state("");
  let notice = $state("");
  let closing = $state(false);
  let scratchOpen = $state(false);
  let mounted = false;
  let codePanel = $state<CodePanelComponent>();
  const dock = getDock();
  const codeVisible = () =>
    !!dock.rect(panels.files) ||
    dock
      .ids()
      .some(
        (panel) =>
          (panel === panels.reader || panel.startsWith(`${panels.reader}:`)) &&
          !!dock.rect(panel),
      );
  let codeLoaded = $state(false);
  const acpChat = () => capabilities.promptQueue;
  const input = createSessionTerminalInput({
    draft,
    drafts: untrack(() => drafts),
    terminal: () => t,
    mounted: () => mounted,
    active: () => active && visible,
    runtime: () => hybrid.runtime,
    surfaceWritable: () => t.tern.writable,
    desktop: () => desktop,
    focusChat: () => stage?.focusChat(),
    focusComposer: () => stage?.focusComposer(),
    editComposer: (value) => stage?.editComposerKey(value),
    hideCode: showInputPanel,
    restoreFocus: () => chrome.restoreInputFocus(),
    error: (message) => (error = message),
    notice: (message) => (notice = message),
  });
  export const referenceInput = {
    paste: (text: string) => input.insertReference(text),
    get draftEnabled() {
      return (capabilities.terminalTools && draft.enabled) || acpChat();
    },
  };
  const sessionId = untrack(() => id);
  const uploadHandlers = createSessionUploadHandlers({
    id: sessionId,
    draft,
    drafts: untrack(() => drafts),
    isMounted: () => mounted,
    isFilesAvailable: () => !!availableFeatures.files,
    insertText: input.insertText,
    setError: (message) => (error = message),
    onUploadNotice: untrack(() => onUploadNotice),
  });
  const pageActive = $derived(cacheTier === "active");
  const chrome = useSessionTerminalChrome({
    id: () => id,
    code: features.code,
    draft,
    drafts: untrack(() => drafts),
    isMounted: () => mounted,
    isActiveAndVisible: () => active && visible,
    isTerminalView: () => capabilities.terminalTools,
    isTerminalVisible: () => terminalVisible(),
    isCodeVisible: codeVisible,
    isDesktop: () => desktop,
    focusFindBar: () => stage?.focusFind(),
    focusComposer: () => chrome.restoreInputFocus(),
    clearTerminalFind: () => t.clearFind(),
    focusFallback: focus,
    fitTerminal: () => t.fit(),
    viewportHeight: () => viewportHeight(),
    keyboardVisibility: () => keyboardVisibility(),
    keyboardDismissed: () => keyboardDismissed(),
    releaseChatEditing: () => stage?.releaseChatEditing(),
    isCodePanelPoppedOut: () => !!codePanel?.isPoppedOut(),
    insertText: input.insertText,
    uploadFiles: uploadHandlers.uploadClipboardFiles(() => uploads),
    setError: (msg) => (error = msg),
    oninfo: (info, conn) => oninfo(info, conn),
    onscrollstate: (state) => onscrollstate?.(state),
  });
  $effect(() => {
    if (availableFeatures.code && chrome.codeShown) codeLoaded = true;
  });
  let lastSide: string | undefined;
  let revealOnReady = false;
  $effect(() => {
    if (!hybrid.info && !hybrid.recoverable && t.connection !== "missing")
      return;
    const side = hybrid.view;
    if (side === "switching" || lastSide === side) return;
    const initialSide = lastSide === undefined;
    lastSide = side;
    if ((revealOnReady || !initialSide) && untrack(() => active))
      void tick().then(() => {
        if (mounted && active) showInputPanel();
      });
  });

  export function showInputPanel() {
    if (!hybrid.info && !hybrid.recoverable && t.connection !== "missing") {
      revealOnReady = true;
      return;
    }
    revealOnReady = false;
    dock.show(panels.terminal);
  }

  function showFind() {
    if (!capabilities.terminalTools) return;
    if (!terminalVisible()) dock.show(panels.terminal);
    chrome.showFind();
  }

  export function openCode() {
    chrome.codeShown = true;
    codeLoaded = true;
    dock.show(panels.files);
  }

  export function focus() {
    input.focus();
  }
  /** The server has no such session, live or archived. */
  export function missing() {
    return hybrid.missing;
  }
  export function revealChat() {
    revealOnReady = false;
    dock.show(panels.terminal);
  }
  export function send(input: string) {
    if (allowsTerminalInput(hybrid.runtime, t.tern.writable)) t.send(input);
  }
  async function runQuickCommand(cmd: QuickCommand) {
    const quick = availableFeatures.quickCommands;
    if (!quick || !capabilities.quickCommands)
      throw new Error(m.s4_quick_commands_unavailable());
    const surface = capabilities.nativeSurface;
    if (surface && !(await t.tern.claim())) {
      if (mounted) error = m.s4_quick_terminal_not_ready();
      return;
    }
    await quick.executeSessionQuickCommand(cmd, {
      id,
      isMounted: () => mounted && capabilities.quickCommands,
      isChatView: acpChat,
      insertOnly: () => surface,
      draft,
      drafts,
      beginInput: input.beginInput,
      insertText: input.insertText,
      resetModifiers: () => t.resetModifiers(),
      submitTerminal: (subId, text, enter, onProgress) =>
        t.submit(subId, text, enter, onProgress),
      getError: () => error,
      setError: (msg) => (error = msg),
    });
    if (surface) chrome.restoreInputFocus();
  }
  const {
    terminal: t,
    hybrid,
    headerTerminal,
    recovery,
    terminalVisible,
  } = useSessionStreams({
    id: sessionId,
    draft,
    drafts: untrack(() => drafts),
    useHybrid: features.chat?.useHybrid,
    chatAvailable: () => chatAvailable,
    seed: untrack(() => initialSeed),
    subscribeRemoved: untrack(() => subscribeRemoved),
    cacheTier: () => cacheTier,
    container: () => container!,
    clipboard: {
      paste: () => void chrome.paste(),
      copySelection: (text, userGesture) =>
        void chrome.copyToClipboard(text, userGesture ?? false),
      openLink: chrome.openLinkDialog,
    },
    userInput: {
      draftEnabled: () => capabilities.terminalTools && draft.enabled,
      focusDraft: () => {
        if (input.active()) stage?.focusComposer();
      },
      key: (event) => stage?.handleTerminalKey(event),
      insertText: (text) => input.insertText(text),
    },
    keyboardDismissed: () => keyboardDismissed(),
    sizeLocked: () => chrome.sizeLocked,
    keyboardHeld: () => chrome.keyboardHeld,
    active: () => active,
    panelVisible: () => !!dock.rect(panels.terminal),
    closing: () => closing,
    feedSession: () => feedSession,
    reopen: (session) => reopen(session),
    onremoved: () => onremoved(),
  });
  const capabilities = $derived(hybrid.runtime.capabilities);
  const sendUnavailable = $derived(deriveSendUnavailable(t));
  const quickUnavailable = $derived(deriveQuickUnavailable(t));
  chrome.syncSessionEffects(hybrid, () => t.info?.generation);
  const files = features.files;
  const chatUploads =
    features.chat && files
      ? files.useChatUpload(
          uploadHandlers.sendChatFile(files.uploadFile),
          (message) => (error = message),
          uploadHandlers.attachments,
        )
      : undefined;
  const chatUploadUnavailable = $derived(deriveChatUploadUnavailable(hybrid));
  function showScratch() {
    draft.scratchUpdatedWhileHidden = false;
    scratchOpen = true;
  }
  const uploads = files?.useUpload(
    () => container!,
    sessionId,
    t,
    uploadHandlers.notifyUploadError,
    uploadHandlers.draftBridge,
    () => !!availableFeatures.files,
  );
  onMount(() => {
    mounted = true;
    input.resumeDraftSubmission();
    return () => (mounted = false);
  });

  function insertVoiceResult(text: string) {
    if (!capabilities.webmuxInput) return;
    features.voice?.applySessionVoiceResult(text, {
      isMounted: () => mounted,
      isChatView: acpChat,
      draft,
      drafts,
      beginInput: input.beginInput,
      insertText: input.insertText,
      setError: (msg) => (error = msg),
      onInserted: () => chrome.restoreInputFocus(),
    });
  }
  const focusTerminal = (event: Event) => chrome.restoreInputFocus(event);
</script>

<div class="hidden">
  {#if features.chat}
    <features.chat.Handoff
      sourceId={availableFeatures.chat && capabilities.handoffSource
        ? hybrid.info?.id
        : undefined}
      children={terminalStage}
    />
  {:else}
    {@render terminalStage(undefined)}
  {/if}
</div>

{#if pageActive && active && visible}
  <SessionTerminalDialogs
    {id}
    features={availableFeatures}
    {draft}
    {drafts}
    {hybrid}
    {chrome}
    filePaste={(event) => uploads?.filePaste(event) ?? false}
    insertText={input.insertText}
    {focusTerminal}
    scratchSaved={input.scratchSaved}
    {onremoved}
    {onarchived}
    bind:closing
    bind:scratchOpen
  />
{/if}

{#snippet terminalStage(chatActions: Snippet | undefined)}
  <SessionTerminalStage
    features={availableFeatures}
    bind:this={stage}
    bind:container
    bind:notice
    codeShown={dock.compact() && codeVisible()}
    {active}
    {pageActive}
    {panels}
    {dockSessionName}
    {dockSessionNumber}
    {onactivate}
    recoveryBusy={recovery.busy}
    recoveryAutoResuming={recovery.autoResuming}
    claimAutoResume={recovery.claimAutoResume}
    onRecoveryBusy={recovery.setBusy}
    {chatActions}
    {id}
    {headerTerminal}
    {documentScroll}
    chatVisible={pageActive &&
      hybrid.runtime.showAcp &&
      !!dock.rect(panels.terminal)}
    {hybrid}
    terminal={t}
    uploads={availableFeatures.files ? uploads : undefined}
    chatUploads={availableFeatures.chat ? chatUploads : undefined}
    {chatUploadUnavailable}
    {sendUnavailable}
    {quickUnavailable}
    {voiceEnabled}
    {draft}
    {drafts}
    draftSaved={input.draftSaved}
    scratchSaved={input.scratchSaved}
    {error}
    pendingCopy={chrome.pendingCopy !== null}
    copyPending={chrome.copyPending}
    dismissCopy={() => (chrome.pendingCopy = null)}
    {showScratch}
    closeSession={() => (closing = true)}
    {closing}
    {reopen}
    {leave}
    {feedSession}
    {showForwards}
    pty={{
      visible: terminalVisible(),
      keyboardHeld: chrome.keyboardHeld,
      findOpen: chrome.findOpen,
      closeFind: chrome.closeFind,
      softInput: input.softInput,
      paste: chrome.paste,
      holdBegin: () => {
        if (draft.enabled && capabilities.terminalTools)
          stage?.openComposerKeyboard(chrome.beginHold);
        else t.keyboard(chrome.beginHold);
      },
    }}
    sizeLocked={chrome.sizeLocked}
    setSizeLocked={chrome.setSizeLocked}
    {showFind}
    {keyboardDismissed}
    toggleDraft={input.toggleDraft}
    sendDraft={input.sendDraft}
    releaseDraftSubmission={input.releaseDraftSubmission}
    runQuickCommand={(cmd) => void runQuickCommand(cmd)}
    manageQuickCommands={() =>
      navigate(buildSettingsHref({ sessionId: id, hash: "quick-commands" }))}
    {focusTerminal}
    {insertVoiceResult}
    onVoiceError={(message) => {
      if (!mounted) return;
      if (!acpChat() || !stage?.setChatVoiceError(message)) error = message;
    }}
    controlNotice={input.controlNotice}
    openFiles={availableFeatures.code ? openCode : undefined}
    review={chrome.review}
    openCodeLocation={chrome.openCodeLocation}
    onChatEditChange={(value) => (chrome.chatEditing = value)}
    onChooseSwitch={() => (chrome.choiceClosed = false)}
  >
    {#snippet codePane()}
      {#if availableFeatures.code && codeLoaded}<availableFeatures.code.Panel
          bind:this={codePanel}
          {id}
          gitFeature={availableFeatures.git}
          visible={codeVisible()}
          docked={{ files: panels.files, reader: panels.reader }}
          connection={hybrid.connection}
          paste={(text) => referenceTarget?.paste(text) ?? "failed"}
          draftEnabled={referenceTarget?.draftEnabled ?? false}
          reveal={chrome.codeTarget}
          sessionCwd={hybrid.info?.cwd ?? ""}
          reportedCwd={hybrid.info?.reportedCwd ?? null}
        />{/if}
    {/snippet}
  </SessionTerminalStage>
{/snippet}
