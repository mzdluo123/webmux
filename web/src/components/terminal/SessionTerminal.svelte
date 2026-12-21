<script lang="ts">
  import { onMount, tick, untrack, type Snippet } from "svelte";
  import { buildSettingsHref } from "../../platform/host-path";
  import { navigate } from "../../platform/api";
  import { useTerminal } from "../../hooks/terminal/terminal.svelte";
  import {
    createSessionUploadHandlers,
    useSessionTerminalChrome,
  } from "../../hooks/terminal/session-terminal-chrome.svelte";
  import { terminalSession } from "../../hooks/sessions/terminal-session";
  import { availableTerminalFeatures } from "../../features/terminal";
  import { useSessionRecovery } from "../../hooks/terminal/session-recovery.svelte";
  import type { QuickCommand } from "../../contracts/schemas";
  import type CodePanelComponent from "../code/CodePanel.svelte";
  import SessionTerminalDialogs from "./SessionTerminalDialogs.svelte";
  import SessionTerminalStage from "./SessionTerminalStage.svelte";
  import type { SessionTerminalProps } from "./session-terminal-props";
  import { getDock } from "../shared/dock-context";
  import {
    createHeaderTerminalView,
    deriveChatUploadUnavailable,
    deriveQuickUnavailable,
    deriveSendUnavailable,
  } from "../../domains/terminal/session-terminal-io";
  import { createSessionTerminalInput } from "../../hooks/terminal/session-terminal-input.svelte";
  import { allowAutomaticInputFocus } from "../../hooks/shared/input-focus";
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
  let seenHybrid = false;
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
  const acpChat = () => hybrid.view === "chat" && !hybrid.info?.ternChat;
  const input = createSessionTerminalInput({
    draft,
    drafts: untrack(() => drafts),
    terminal: () => t,
    mounted: () => mounted,
    active: () => active && visible,
    chat: acpChat,
    nativeComposer: () => ternChat,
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
      return draft.enabled || acpChat();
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
  const initialRecord = untrack(() => initialSeed?.record);
  const initialSession = untrack(() => initialSeed?.session);
  const initialTerminalConnection = untrack(() => {
    if (!availableFeatures.chat) return "connecting" as const;
    if (initialRecord) return "missing" as const;
    if (
      initialSession?.state === "active" &&
      initialSession.view === "chat" &&
      !initialSession.ternChat
    )
      return "moved" as const;
    return "connecting" as const;
  });
  const terminalShown = () => hybrid.view !== "switching" && !acpChat();
  const terminalVisible = () =>
    pageActive && !!dock.rect(panels.terminal) && terminalShown();
  const chrome = useSessionTerminalChrome({
    id: () => id,
    code: features.code,
    draft,
    drafts: untrack(() => drafts),
    isMounted: () => mounted,
    isActiveAndVisible: () => active && visible,
    isTerminalView: () => hybrid.view === "terminal",
    isTerminalVisible: terminalVisible,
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
  $effect(() => {
    if (terminalVisible()) {
      if (window.scrollX || window.scrollY) window.scrollTo(0, 0);
      void tick().then(() => t.fit());
    }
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
    if (hybrid.view !== "terminal") return;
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
  export function revealChat() {
    revealOnReady = false;
    dock.show(panels.terminal);
  }
  export function send(input: string) {
    t.send(input);
  }
  async function runQuickCommand(cmd: QuickCommand) {
    if (!availableFeatures.quickCommands)
      throw new Error(m.s4_quick_commands_unavailable());
    return availableFeatures.quickCommands.executeSessionQuickCommand(cmd, {
      id,
      isMounted: () => mounted,
      isChatView: acpChat,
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
  }
  const t = useTerminal(
    () => container!,
    untrack(() => id),
    {
      paste: () => void chrome.paste(),
      copySelection: (text, userGesture) =>
        void chrome.copyToClipboard(text, userGesture ?? false),
      openLink: chrome.openLinkDialog,
    },
    terminalVisible,
    {
      draftEnabled: () => draft.enabled,
      focusDraft: () => {
        if (input.active()) stage?.focusComposer();
      },
      key: (event) => stage?.handleTerminalKey(event),
      insertText: (text) => input.insertText(text),
    },
    () => keyboardDismissed(),
    () => chrome.sizeLocked,
    () => active && allowAutomaticInputFocus(),
    false,
    () => chrome.keyboardHeld,
    initialTerminalConnection,
  );
  const sendUnavailable = $derived(deriveSendUnavailable(t));
  const quickUnavailable = $derived(deriveQuickUnavailable(t));
  const hybrid = features.chat
    ? features.chat.useHybrid(
        untrack(() => id),
        t,
        untrack(() => drafts),
        draft,
        false,
        untrack(() => subscribeRemoved),
        () => chatAvailable,
        () => cacheTier,
        {
          initialRecord,
          initialSession,
          isResuming: () => recovery.resuming,
        },
      )
    : terminalSession(t);
  const ternChat = $derived(
    !!hybrid.info?.ternChat &&
      hybrid.info.view === "chat" &&
      !hybrid.recoverable,
  );
  const recovery = useSessionRecovery({
    id: () => id,
    pageActive: () => pageActive,
    closing: () => closing,
    hasChat: () => Boolean(features.chat),
    terminalConnection: () => t.connection,
    chatConnection: () => (features.chat ? hybrid.chat.connection : undefined),
    recoverable: () => hybrid.recoverable,
    liveSession: () => hybrid.liveSession,
    feedSession: () => feedSession,
    reopen: (session) => reopen(session),
  });
  $effect(() => {
    t.setCacheTier(cacheTier);
  });
  chrome.syncSessionEffects(
    hybrid,
    () => t.connection,
    () => t.info?.generation,
  );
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
  const headerTerminal = createHeaderTerminalView(
    hybrid,
    t,
    terminalShown,
    () => recovery.resuming,
  );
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
  $effect(() => {
    const record = hybrid.recoverable;
    if (hybrid.known) seenHybrid = true;
    if (record && hybrid.view === "recovery")
      untrack(() => oninfo(record, t.connection));
    if (hybrid.missing && seenHybrid) untrack(onremoved);
  });

  onMount(() => {
    mounted = true;
    input.resumeDraftSubmission();
    return () => (mounted = false);
  });

  function insertVoiceResult(text: string) {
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
      sourceId={availableFeatures.chat && !hybrid.info?.ternChat
        ? (hybrid.info?.id ?? hybrid.recoverable?.id)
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
    chatVisible={pageActive && acpChat() && !!dock.rect(panels.terminal)}
    {ternChat}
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
    terminalShown={terminalShown()}
    terminalVisible={terminalVisible()}
    sizeLocked={chrome.sizeLocked}
    setSizeLocked={chrome.setSizeLocked}
    keyboardHeld={chrome.keyboardHeld}
    findOpen={chrome.findOpen}
    {showFind}
    closeFind={chrome.closeFind}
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
      if (hybrid.view !== "chat" || !stage?.setChatVoiceError(message))
        error = message;
    }}
    softInput={input.softInput}
    controlNotice={input.controlNotice}
    paste={chrome.paste}
    holdBegin={() => {
      if (draft.enabled) stage?.openComposerKeyboard(chrome.beginHold);
      else t.keyboard(chrome.beginHold);
    }}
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
          connection={acpChat() ? hybrid.chat.connection : t.connection}
          paste={(text) => referenceTarget?.paste(text) ?? "failed"}
          draftEnabled={referenceTarget?.draftEnabled ?? false}
          reveal={chrome.codeTarget}
          sessionCwd={hybrid.info?.cwd ?? ""}
          reportedCwd={hybrid.info?.reportedCwd ?? null}
        />{/if}
    {/snippet}
  </SessionTerminalStage>
{/snippet}
