<script lang="ts">
  import IconChat from "~icons/tabler/message";
  import IconTerminal from "~icons/tabler/terminal";
  import type { ButtonSize, ButtonVariant } from "$lib/components/ui/button";
  import DockPanel from "../shared/DockPanel.svelte";
  import { paneEnter } from "../../hooks/shared/pane-enter";
  import { bottomToolbar } from "../../hooks/terminal/bottom-toolbar-preference.svelte";
  import { m } from "$lib/paraglide/messages.js";
  import SessionTerminalFallback from "./SessionTerminalFallback.svelte";
  import SessionTerminalPty from "./SessionTerminalPty.svelte";
  import TerminalPaneStatus from "./TerminalPaneStatus.svelte";
  import TerminalHeader from "./TerminalHeader.svelte";
  import TerminalSessionIdentity from "./TerminalSessionIdentity.svelte";
  import TerminalInputComposer from "./TerminalInputComposer.svelte";
  import TerminalNotices from "./TerminalNotices.svelte";
  import type ChatViewComponent from "../chat/ChatView.svelte";
  import type { SessionTerminalStageProps } from "./session-terminal-stage-props";

  let {
    id,
    features,
    panels,
    dockSessionName,
    dockSessionNumber,
    active,
    pageActive = true,
    onactivate,
    recoveryBusy,
    recoveryAutoResuming,
    claimAutoResume,
    onRecoveryBusy,
    chatActions,
    headerTerminal,
    codeShown,
    documentScroll,
    chatVisible,
    hybrid,
    terminal,
    uploads,
    chatUploads,
    chatUploadUnavailable,
    sendUnavailable,
    quickUnavailable,
    voiceEnabled,
    draft,
    drafts,
    draftSaved,
    scratchSaved,
    error,
    pendingCopy,
    copyPending,
    dismissCopy,
    notice = $bindable(),
    showScratch,
    closeSession,
    closing,
    reopen,
    leave,
    feedSession,
    showForwards,
    pty,
    sizeLocked,
    setSizeLocked,
    showFind,
    keyboardDismissed,
    toggleDraft,
    sendDraft,
    releaseDraftSubmission,
    runQuickCommand,
    manageQuickCommands,
    focusTerminal,
    insertVoiceResult,
    onVoiceError,
    controlNotice,
    codePane: codeContent,
    openFiles,
    review,
    openCodeLocation,
    onChatEditChange,
    onChooseSwitch,
    container = $bindable(),
  }: SessionTerminalStageProps = $props();

  let fileInput = $state<{ open(): void }>();
  let ptyPane = $state<SessionTerminalPty>();
  let chatView = $state<ChatViewComponent>();
  let composer = $state<TerminalInputComposer>();
  const paneName = $derived(
    dockSessionName || headerTerminal.info?.title || id,
  );
  const paneTitle = $derived(
    dockSessionNumber ? `${paneName} · ${dockSessionNumber}` : paneName,
  );

  export function focusFind() {
    ptyPane?.focusFind();
  }
  export function focusChat() {
    chatView?.focus();
  }
  export function focusComposer() {
    composer?.focus();
  }
  export function editComposerKey(input: string) {
    composer?.editKey(input);
  }
  export function handleTerminalKey(event: KeyboardEvent) {
    return composer?.terminalKey(event);
  }
  export function openComposerKeyboard(
    beginHold: (target: EventTarget) => void,
  ) {
    composer?.keyboard(beginHold);
  }
  export function releaseChatEditing() {
    chatView?.releaseEditing();
  }
  export function setChatVoiceError(message: string): boolean {
    if (!chatView) return false;
    chatView.setVoiceError(message);
    return true;
  }

  const capabilities = $derived(hybrid.runtime.capabilities);
  const noticesInTerminal = $derived(pty.visible && capabilities.terminalTools);
  const recoveryOverlay = $derived(
    !!features.chat &&
      !!hybrid.recoverable &&
      !closing &&
      (recoveryBusy || recoveryAutoResuming),
  );
</script>

{#snippet voiceButton(
  side: "top" | "bottom",
  size?: ButtonSize,
  variant?: ButtonVariant,
)}
  {#if features.voice}<features.voice.Button
      {size}
      {variant}
      disabled={features.voice.isVoiceDisabled(hybrid, terminal, draft)}
      onmousedown={(event) => {
        if (side === "top" && !hybrid.runtime.showAcp) event.preventDefault();
      }}
      onresult={insertVoiceResult}
      onerror={onVoiceError}
    />{/if}
{/snippet}
{#snippet draftVoice()}
  {@render voiceButton("top", "icon-sm", "ghost")}
{/snippet}
{#snippet quickMenu(
  side: "top" | "bottom" | "submenu",
  size?: ButtonSize,
  variant?: ButtonVariant,
)}
  <!-- In the terminal view the microphone lives in the draft box only. -->
  {#if side !== "submenu" && voiceEnabled && capabilities.promptQueue}
    {@render voiceButton(side, size, variant)}
  {/if}
  {#if features.quickCommands && capabilities.quickCommands}<features.quickCommands.Menu
      commands={features.quickCommands.availableCommands(!!features.files)}
      target={capabilities.promptQueue || capabilities.nativeSurface
        ? "chat"
        : draft.enabled
          ? "draft"
          : "terminal"}
      unavailable={quickUnavailable}
      disabled={capabilities.promptQueue
        ? hybrid.missing
        : capabilities.nativeSurface
          ? !terminal.tern.writable && !terminal.tern.claimable
          : terminal.connection === "missing"}
      {side}
      {size}
      {variant}
      run={runQuickCommand}
      manage={manageQuickCommands}
      onCloseAutoFocus={focusTerminal}
    />{/if}
{/snippet}
{#snippet recovery()}
  {#if features.chat && hybrid.recoverable && !closing && (pageActive || recoveryBusy)}<features.chat.Recovery
      record={hybrid.recoverable}
      {claimAutoResume}
      autoResuming={recoveryAutoResuming}
      onbusy={onRecoveryBusy}
      onresumed={reopen}
      {leave}
    />{/if}
{/snippet}

{#snippet paneHeader()}
  <TerminalHeader
    {features}
    {chatActions}
    terminal={headerTerminal}
    taskHistory={capabilities.nativeSurface
      ? ptyPane?.taskHistory()
      : undefined}
    surfaceQuickCommands={capabilities.nativeSurface &&
      (!bottomToolbar.shown || !terminal.tern.writable)}
    {draft}
    uploading={uploads?.progress != null}
    {sizeLocked}
    {setSizeLocked}
    {codeShown}
    {quickMenu}
    {openFiles}
    fileLabel={`${m.s5_file_tree()} · ${paneName}`}
    openUpload={uploads && features.files ? () => fileInput?.open() : undefined}
    {toggleDraft}
    {showScratch}
    {showFind}
    close={closeSession}
    hybrid={hybrid.known ? hybrid : undefined}
  />
{/snippet}
{#snippet paneNotices()}
  {#if !noticesInTerminal}{@render sessionNotices()}{/if}
  {@render recovery()}
{/snippet}

{#snippet sessionNotices()}
  <div class="flex shrink-0 flex-col bg-background">
    {#if capabilities.nativeSurface}
      <SessionTerminalFallback {terminal} />
    {/if}
    <TerminalNotices
      {leave}
      {terminal}
      {uploads}
      hideUploadProgress={capabilities.terminalInput}
      {features}
      {draft}
      {draftSaved}
      {error}
      {pendingCopy}
      {copyPending}
      {dismissCopy}
      bind:notice
      {showScratch}
      dismissScratch={() => (draft.scratchUpdatedWhileHidden = false)}
      notices={hybrid.notices}
      dismiss={(key) => hybrid.dismiss(key)}
      hideMissing={closing || !!hybrid.recoverable || !hybrid.missing}
      lookupError={closing ? "" : hybrid.lookupError}
      retryLookup={hybrid.retryLookup}
      session={id}
      listening={hybrid.runtime.showAcp
        ? (feedSession?.listeningPorts ?? hybrid.info?.listeningPorts)
        : capabilities.terminalInput
          ? hybrid.info?.listeningPorts
          : undefined}
      {showForwards}
    />
    {#if features.chat && hybrid.connector && capabilities.terminalTools}
      <div class="shrink-0 border-b px-4 py-2">
        <features.chat.ConnectorHint
          connector={hybrid.connector}
          detail={m.s4_connector_recheck_hint()}
          ondismiss={() => hybrid.dismissConnector()}
        />
      </div>
    {/if}
  </div>
{/snippet}

<DockPanel
  id={panels.terminal}
  title={paneTitle}
  icon={hybrid.view === "chat" ? IconChat : IconTerminal}
  {onactivate}
  commands={paneHeader}
>
  {#snippet titleContent(children, compact)}
    {#if compact}
      <TerminalSessionIdentity
        terminal={headerTerminal}
        compact
        agent={hybrid.view === "chat" ? headerTerminal.info?.agent : undefined}
      />
    {:else}
      <TerminalPaneStatus terminal={headerTerminal} {children} />
    {/if}
  {/snippet}
  {#snippet children(visible)}
    {#if features.files && uploads}<features.files.Input
        bind:this={fileInput}
        upload={uploads.uploadFiles}
      />{/if}
    {@render paneNotices()}
    {#if hybrid.runtime.showAcp && !recoveryOverlay}{@render chatPane()}{/if}
    <div
      class="session-terminal split-terminal relative flex min-h-0 flex-1 flex-col"
      class:hidden={hybrid.runtime.showAcp || recoveryOverlay}
      data-bottom-toolbar={bottomToolbar.mode}
      data-session-id={id}
      data-visible={visible}
      data-active={active}
      data-input-view={hybrid.view}
    >
      {#if active && noticesInTerminal}
        <div class="absolute inset-x-0 top-0 z-30">
          {@render sessionNotices()}
        </div>
      {/if}
      <!-- Keep the host measurable so a chat-first session can mount xterm
           and draw its first frame while progress covers the pane. -->
      {#if features.chat && hybrid.view === "switching"}
        <div class="absolute inset-0 z-30 bg-background">
          <features.chat.SwitchProgress
            target={hybrid.target}
            steps={hybrid.steps}
            awaitingChoice={hybrid.awaitingChoice}
            onchoose={onChooseSwitch}
          />
        </div>
      {/if}
      <SessionTerminalPty
        bind:this={ptyPane}
        {active}
        bind:container
        {features}
        {hybrid}
        {terminal}
        {uploads}
        {draft}
        {draftSaved}
        {scratchSaved}
        {sizeLocked}
        {showFind}
        {toggleDraft}
        {controlNotice}
        {pty}
        {quickMenu}
        {draftPane}
      />
    </div>
  {/snippet}
</DockPanel>

{#snippet chatPane()}
  {#if features.chat && chatUploads}
    <div
      class={[
        "flex min-h-0 flex-1 flex-col",
        !documentScroll && "h-full overflow-hidden",
      ]}
      use:paneEnter={true}
    >
      <features.chat.ChatView
        bind:this={chatView}
        sessionId={id}
        visible={chatVisible}
        model={hybrid.chat.model}
        chat={hybrid.chat.state}
        connection={hybrid.chat.connection}
        {draft}
        {drafts}
        uploads={chatUploads}
        uploadUnavailable={chatUploadUnavailable}
        location={hybrid.info}
        actions={hybrid.actions}
        onreview={features.code ? review : undefined}
        onopenlocation={features.code ? openCodeLocation : undefined}
        onterminal={() => hybrid.request("terminal")}
        {quickMenu}
        {documentScroll}
        oneditchange={onChatEditChange}
      />
    </div>
  {/if}
{/snippet}
{@render codeContent()}
{#snippet draftPane()}
  <TerminalInputComposer
    bind:this={composer}
    {draft}
    {drafts}
    {keyboardDismissed}
    unavailable={sendUnavailable}
    target={terminal.info?.title || id}
    openScratch={showScratch}
    send={() => sendDraft()}
    resend={() => sendDraft(true)}
    release={releaseDraftSubmission}
    filePaste={(event) => uploads?.filePaste(event) ?? false}
    {controlNotice}
    voice={voiceEnabled ? draftVoice : undefined}
  />
{/snippet}
