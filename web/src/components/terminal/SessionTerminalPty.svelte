<script lang="ts">
  import type { Snippet } from "svelte";
  import type { ButtonSize, ButtonVariant } from "$lib/components/ui/button";
  import { allowsTerminalInput } from "../../domains/sessions/session-runtime";
  import { paneEnter } from "../../hooks/shared/pane-enter";
  import DraftToggle from "./DraftToggle.svelte";
  import TerminalFindBar from "./TerminalFindBar.svelte";
  import TerminalViewport from "./TerminalViewport.svelte";
  import TerminalWorkspace from "./TerminalWorkspace.svelte";
  import type { SessionTerminalStageProps } from "./session-terminal-stage-props";

  type Props = Pick<
    SessionTerminalStageProps,
    | "active"
    | "features"
    | "hybrid"
    | "terminal"
    | "uploads"
    | "draft"
    | "draftSaved"
    | "scratchSaved"
    | "sizeLocked"
    | "showFind"
    | "toggleDraft"
    | "controlNotice"
    | "pty"
    | "container"
  > & {
    quickMenu: Snippet<["top" | "bottom", ButtonSize?, ButtonVariant?]>;
    draftPane: Snippet;
  };
  let {
    active,
    features,
    hybrid,
    terminal,
    uploads,
    draft,
    draftSaved,
    scratchSaved,
    sizeLocked,
    showFind,
    toggleDraft,
    controlNotice,
    pty,
    container = $bindable(),
    quickMenu,
    draftPane,
  }: Props = $props();
  const capabilities = $derived(hybrid.runtime.capabilities);
  let findPanel = $state<TerminalFindBar>();
  let surfacePanel = $state<{ taskHistory(): (() => void) | undefined }>();
  export function taskHistory() {
    return surfacePanel?.taskHistory();
  }
  export function focusFind() {
    findPanel?.focus();
  }
</script>

<!-- One persistent xterm host for ANSI, native surfaces and the first draw
     underneath a switch. Only ordinary terminals own the WebMux draft. -->
<TerminalWorkspace
  draftOpen={draft.enabled && capabilities.terminalTools}
  onfind={capabilities.terminalTools ? showFind : undefined}
  {terminalPane}
  {draftPane}
/>

{#snippet terminalPane()}
  <div
    class="h-full min-h-0"
    inert={hybrid.view === "switching"}
    use:paneEnter={hybrid.known && capabilities.terminalInput}
  >
    <TerminalViewport
      bind:container
      {terminal}
      visible={pty.visible}
      interactive={allowsTerminalInput(hybrid.runtime, terminal.tern.writable)}
      checking={!!hybrid.checkingRecord}
      sizeLocked={sizeLocked || pty.keyboardHeld}
      findOpen={pty.findOpen && capabilities.terminalTools}
      {uploads}
      {quickMenu}
      send={pty.softInput}
      toggle={(key) => {
        if (draft.enabled && capabilities.terminalTools) controlNotice();
        else terminal.toggleModifier(key);
      }}
      lock={(key) => {
        if (draft.enabled && capabilities.terminalTools) controlNotice();
        else terminal.lockModifier(key);
      }}
      paste={pty.paste}
      keyboard={pty.holdBegin}
    >
      {#snippet draftToggle()}
        {#if capabilities.terminalTools}
          <DraftToggle
            size="icon-xs"
            class="sm:hidden"
            {draft}
            {draftSaved}
            {scratchSaved}
            disabled={terminal.connection === "missing"}
            toggle={toggleDraft}
          />
        {/if}
      {/snippet}
      {#snippet surface()}
        {#if capabilities.nativeSurface && features.chat}
          <features.chat.TernSurface
            bind:this={surfacePanel}
            transport={terminal.tern}
            {active}
            escape={() => terminal.send("\x1b")}
            visible={pty.visible}
            focusTerminal={terminal.focus}
          />
        {/if}
      {/snippet}
      {#snippet findBar()}
        {#if capabilities.terminalTools}
          <TerminalFindBar
            bind:this={findPanel}
            open={pty.findOpen}
            {terminal}
            onclose={pty.closeFind}
          />
        {/if}
      {/snippet}
      {#snippet uploadProgress()}
        {#if capabilities.terminalInput && features.files && uploads?.progress}
          <features.files.Progress
            variant="floating"
            offset={pty.findOpen && capabilities.terminalTools}
            progress={uploads.progress}
            cancel={() => uploads?.cancel()}
          />
        {/if}
      {/snippet}
    </TerminalViewport>
  </div>
{/snippet}
