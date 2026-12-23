<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import { untrack, type Snippet } from "svelte";
  import { createChatScrollMode } from "../../hooks/chat/chat-scroll-mode.svelte";
  import type { ButtonSize, ButtonVariant } from "$lib/components/ui/button";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import FileDropZone from "../shared/FileDropZone.svelte";
  import JumpToLatestButton from "../shared/JumpToLatestButton.svelte";
  import type { ChatActions, RequestAnswer } from "../../platform/chat-api";
  import { groupTimeline, type ChatModel } from "../../domains/chat/chat-model";
  import { conversationTurns } from "../../domains/chat/conversation-turns";
  import { errorMessage } from "../../platform/error";
  import type { ChatUploads } from "../../hooks/shared/upload.svelte";
  import { observeTranscriptResize } from "../../hooks/chat/transcript-resize";
  import type { ChatCodeLinkHandler } from "../../domains/code/markdown-link";
  import type {
    ChatRequest,
    ChatState,
    SessionInfo,
  } from "../../contracts/schemas";
  import type {
    TerminalDraft,
    TerminalDrafts,
  } from "../../domains/terminal/terminal-draft.svelte";
  import type { Connection } from "../../platform/ws-contracts";
  import ChatComposer from "./ChatComposer.svelte";
  import ChatLocation from "./ChatLocation.svelte";
  import ChatPlan from "./ChatPlan.svelte";
  import ChatQueue from "./ChatQueue.svelte";
  import ChatTurnStatus from "./ChatTurnStatus.svelte";
  import ConversationTurns from "./ConversationTurns.svelte";
  import FormPrompt from "./FormPrompt.svelte";
  import PermissionPrompt from "./PermissionPrompt.svelte";
  import ChatTranscript from "./ChatTranscript.svelte";

  let {
    sessionId,
    visible = true,
    active = true,
    model,
    chat,
    connection,
    draft,
    drafts,
    uploads,
    actions,
    unavailable = "",
    uploadUnavailable = "",
    location,
    onreview,
    onopenlocation,
    onterminal,
    quickMenu,
    documentScroll = false,
    oneditchange,
  }: {
    sessionId?: string;
    visible?: boolean;
    active?: boolean;
    model: ChatModel;
    chat: ChatState | undefined;
    connection: Connection;
    draft: TerminalDraft;
    drafts: TerminalDrafts;
    uploads: ChatUploads;
    actions: ChatActions;
    unavailable?: string;
    uploadUnavailable?: string;
    location?: Pick<SessionInfo, "workspace" | "cwd"> &
      Partial<Pick<SessionInfo, "view">>;
    onreview?: (path: string) => void;
    onopenlocation?: ChatCodeLinkHandler;
    onterminal: () => void;
    quickMenu?: Snippet<["top" | "bottom", ButtonSize?, ButtonVariant?]>;
    documentScroll?: boolean;
    oneditchange?: (editing: boolean) => void;
  } = $props();

  let root = $state<HTMLDivElement | null>(null);
  let scroller = $state<HTMLElement | null>(null);
  let transcript = $state<HTMLDivElement | null>(null);
  let transcriptView = $state<ChatTranscript>();
  let dock = $state<HTMLDivElement | null>(null);
  let stick = $state(true);
  let activeTurnId = $state("");
  let error = $state("");
  let answering = $state(false);
  let composer = $state<ChatComposer>();
  let resizeFollower: ReturnType<typeof observeTranscriptResize> | undefined;
  const scrollMode = createChatScrollMode({
    root: () => root,
    viewport: () => scroller,
    scrollRoot,
    documentScroll: () => documentScroll,
    visible: () => visible,
    following: () => stick,
    scrollToBottom,
    follow,
    onEditingChange: (value) => oneditchange?.(value),
  });
  export function focus() {
    composer?.focus();
  }
  export function setVoiceError(message: string) {
    error = message;
  }
  export function releaseEditing() {
    scrollMode.releaseEditing();
  }
  const entries = $derived(groupTimeline(model.entries));
  // The newest agent reply of a running turn is still streaming.
  const liveMessageId = $derived.by(() => {
    if (!chat?.turn.running) return undefined;
    const last = entries.at(-1);
    return last?.type === "message" && last.role === "agent"
      ? last.id
      : undefined;
  });
  const turns = $derived(conversationTurns(model.entries));
  const turnIds = $derived(new Set(turns.flatMap((item) => item.messageIds)));
  const request = $derived(chat?.requests[0]);
  const requestTool = $derived.by(() => {
    const at = request?.toolCallId
      ? model.index.get(`tool:${request.toolCallId}`)
      : undefined;
    const entry = at === undefined ? undefined : model.entries[at];
    return entry?.type === "tool" ? entry : undefined;
  });
  const emptyWaiting: readonly {
    id: string;
    kind: ChatRequest["kind"];
  }[] = [];
  const waiting = $derived.by(() => {
    const requests = chat?.requests;
    if (!requests?.length) return emptyWaiting;
    const ids = requests.flatMap((item) =>
      item.toolCallId ? [{ id: item.toolCallId, kind: item.kind }] : [],
    );
    return ids.length ? ids : emptyWaiting;
  });
  const preview = (path: string) => uploads.preview?.(path);
  const blocked = $derived(
    unavailable ||
      (chat?.recovery || connection === "exited" || connection === "missing"
        ? m.s3_blocked_interrupted_resume()
        : connection !== "connected" || !chat
          ? m.s3_connecting_chat()
          : location?.view === "terminal"
            ? m.s3_blocked_not_on_chat()
            : ""),
  );
  const uploadBlocked = $derived(blocked || uploadUnavailable);

  function scrollRoot(): HTMLElement | null {
    return documentScroll
      ? ((document.scrollingElement as HTMLElement | null) ??
          document.documentElement)
      : scroller;
  }
  function scrollToBottom() {
    const target = scrollRoot();
    if (!target) return;
    stick = true;
    if (documentScroll) window.scrollTo(0, target.scrollHeight);
    else target.scrollTop = target.scrollHeight;
    scrollMode.recordOffset(documentScroll ? window.scrollY : target.scrollTop);
  }
  let activeTurnFrame = 0;
  let turnJumpFrame = 0;
  let jumpingToTurn = false;
  $effect(() => () => cancelAnimationFrame(turnJumpFrame));
  function updateActiveTurn() {
    const target = scrollRoot();
    if (!target || !transcript || !turns.length) {
      activeTurnId = "";
      return;
    }
    const elements = transcript.querySelectorAll<HTMLElement>(
      "[data-conversation-message]",
    );
    if (!elements.length) {
      activeTurnId = "";
      return;
    }
    // Scrolled to the end, the last message can sit below the reading line
    // (a compact transcript where tools are folded shows several turns at
    // once); mark it anyway without calling getBoundingClientRect across
    // every message in a long conversation.
    const top = documentScroll ? window.scrollY : target.scrollTop;
    const height = documentScroll ? window.innerHeight : target.clientHeight;
    if (top + height >= target.scrollHeight - 32) {
      activeTurnId =
        elements[elements.length - 1]?.dataset.conversationMessage ?? "";
      return;
    }
    const viewportTop = documentScroll ? 0 : target.getBoundingClientRect().top;
    const readingLine = viewportTop + (documentScroll ? 64 : 16);
    let lo = 0;
    let hi = elements.length - 1;
    let best = 0;
    while (lo <= hi) {
      const mid = (lo + hi) >> 1;
      if (elements[mid]!.getBoundingClientRect().top <= readingLine) {
        best = mid;
        lo = mid + 1;
      } else {
        hi = mid - 1;
      }
    }
    activeTurnId = elements[best]?.dataset.conversationMessage ?? "";
  }
  function scheduleActiveTurn() {
    if (activeTurnFrame) return;
    activeTurnFrame = requestAnimationFrame(() => {
      activeTurnFrame = 0;
      updateActiveTurn();
    });
  }
  function follow() {
    const target = scrollRoot();
    if (!target) return;
    const top = documentScroll ? window.scrollY : target.scrollTop;
    const height = documentScroll ? window.innerHeight : target.clientHeight;

    const sameOffset = top === scrollMode.offset;
    if (scrollMode.recordOffset(top)) resizeFollower?.interrupt();
    stick = jumpingToTurn
      ? false
      : (stick && (sameOffset || scrollMode.layoutOnlyScroll)) ||
        top + height >= target.scrollHeight - 32;
    scheduleActiveTurn();
  }
  $effect(() => {
    void turns;
    scheduleActiveTurn();
    return () => {
      cancelAnimationFrame(activeTurnFrame);
      activeTurnFrame = 0;
    };
  });
  function jumpToTurn(id: string) {
    transcriptView?.reveal(id);
    const message = transcript?.querySelector<HTMLElement>(
      `[data-conversation-message="${CSS.escape(id)}"]`,
    );
    const target = scrollRoot();
    if (!message || !target || !message.getClientRects().length) return false;
    // Historical reading must not be undone by the next streaming update.
    // Keep the pause through the jump's scroll event, including when the
    // target is clamped to the maximum scroll offset.
    cancelAnimationFrame(turnJumpFrame);
    jumpingToTurn = true;
    stick = false;
    activeTurnId = id;
    const align = () => {
      const currentTarget = scrollRoot();
      if (!currentTarget || !message.isConnected) return;
      const viewportTop = documentScroll
        ? 0
        : currentTarget.getBoundingClientRect().top + currentTarget.clientTop;
      const margin = Number.parseFloat(
        getComputedStyle(message).scrollMarginTop,
      );
      const top =
        (documentScroll ? window.scrollY : currentTarget.scrollTop) +
        message.getBoundingClientRect().top -
        viewportTop -
        margin;
      // Scroll only the owner viewport, never its clipped pane or the page.
      if (documentScroll) window.scrollTo({ top, behavior: "instant" });
      else currentTarget.scrollTo({ top, behavior: "instant" });
    };
    align();
    follow();
    turnJumpFrame = requestAnimationFrame(() => {
      // Re-align once after any newly revealed off-screen messages mount.
      align();
      follow();
      turnJumpFrame = requestAnimationFrame(() => {
        turnJumpFrame = 0;
        jumpingToTurn = false;
      });
    });
    return true;
  }
  // The viewport belongs to ScrollArea, which takes no scroll handler.
  $effect(() => {
    if (documentScroll) {
      window.addEventListener("scroll", follow, { passive: true });
      return () => window.removeEventListener("scroll", follow);
    }
    const element = scroller;
    if (!element) return;
    element.addEventListener("scroll", follow, { passive: true });
    return () => element.removeEventListener("scroll", follow);
  });
  function latest() {
    cancelAnimationFrame(turnJumpFrame);
    turnJumpFrame = 0;
    jumpingToTurn = false;
    transcriptView?.clearReveal();
    stick = true;
    scrollToBottom();
  }
  // New output keeps the newest entry in view unless the reader scrolled up.
  $effect(() => {
    void entries;
    void request;
    void chat?.turn.running;
    if (untrack(() => stick)) scrollToBottom();
  });
  // The composer growing (a tap on the compact bar) or the on-screen keyboard
  // shrinks the transcript from below: a reader at the end stays at the end.
  $effect(() => {
    if (!scroller) return;
    const follower = observeTranscriptResize({
      viewport: scroller,
      transcript,
      dock,
      scrollRoot,
      following: () => stick,
      jumping: () => jumpingToTurn,
      scrollToBottom,
      onResize: scheduleActiveTurn,
      onManualScroll: scrollMode.markManualScroll,
    });
    resizeFollower = follower;
    return () => {
      follower.dispose();
      resizeFollower = undefined;
    };
  });

  function answer(requestId: string, reply: RequestAnswer) {
    answering = true;
    actions
      .answer(requestId, reply)
      .then(
        () => (error = ""),
        (err: unknown) => (error = errorMessage(err)),
      )
      .finally(() => (answering = false));
  }
</script>

<FileDropZone
  bind:ref={root}
  class="@container relative flex h-full min-h-0 flex-col bg-background"
  data-chat-view
  data-document-scroll={documentScroll ? "true" : undefined}
  role="region"
  aria-label={m.s3_view_chat()}
  {uploads}
  blocked={!!uploadBlocked}
  label={m.s3_drop_files_to_chat()}
  onfocusin={scrollMode.focusEditing}
  onfocusout={() => {
    requestAnimationFrame(scrollMode.syncEditing);
  }}
>
  <div class="relative flex min-h-0 flex-1 flex-col">
    <ScrollArea
      data-chat-transcript-scroll
      bind:viewportRef={scroller}
      type="hover"
      class="min-h-0 flex-1 [&_[data-slot=scroll-area-viewport]>div]:!block"
      scrollbarYClasses="[&_[data-slot=scroll-area-thumb]]:bg-foreground/25 hover:[&_[data-slot=scroll-area-thumb]]:bg-foreground/40"
    >
      <div
        bind:this={transcript}
        class="mx-auto flex max-w-3xl flex-col gap-2.5 px-4 py-6"
      >
        <ChatTurnStatus mode="notices" truncated={model.truncated} {chat} />
        <ChatTranscript
          bind:this={transcriptView}
          {sessionId}
          {visible}
          {entries}
          {turnIds}
          {documentScroll}
          {scroller}
          following={stick}
          {preview}
          {waiting}
          {liveMessageId}
          {onreview}
          {onopenlocation}
          onjump={jumpToTurn}
        />
        <ChatTurnStatus {chat} entries={model.entries} {request} />
      </div>
    </ScrollArea>
    {#if turns.length > 1}
      <ConversationTurns
        items={turns}
        entries={model.entries}
        activeId={activeTurnId}
        {documentScroll}
        onselect={jumpToTurn}
      />
    {/if}
    {#if chat?.plan?.entries.length}
      <!-- Wide panes leave empty space right of the centred transcript: pin
           the plan there instead of stacking it above the input. -->
      <div
        class="pointer-events-none absolute top-3 right-6 bottom-6 z-10 hidden w-60 @[82rem]:flex @[82rem]:flex-col"
      >
        <ChatPlan plan={chat.plan} variant="panel" />
      </div>
    {/if}
    {#if !stick && !documentScroll}
      <!-- Anchored to the message area, so a taller composer never covers it. -->
      <JumpToLatestButton
        class="absolute bottom-3 left-1/2 z-10 -translate-x-1/2"
        onclick={latest}
      />
    {/if}
  </div>
  <div
    bind:this={dock}
    data-chat-dock
    data-bottom-dock
    class={[
      "relative mx-auto w-full max-w-3xl space-y-2 px-3 pb-safe-2 sm:px-4",
      !documentScroll && "[@media(height<480px)]:overflow-y-auto",
      !documentScroll &&
        (error || chat?.connectorMissing || chat?.authRequired
          ? "[@media(height<480px)]:max-h-[calc(100%-min(4rem,18dvh))]"
          : "[@media(height<480px)]:max-h-full"),
    ]}
  >
    {#if !stick && documentScroll}
      <div
        class="pointer-events-none absolute inset-x-0 bottom-full pb-3 text-center"
      >
        <JumpToLatestButton class="pointer-events-auto" onclick={latest} />
      </div>
    {/if}
    <ChatTurnStatus mode="dock" {error} {unavailable} {onterminal} {chat} />
    {#if chat?.plan?.entries.length}
      <div class="@[82rem]:hidden"><ChatPlan plan={chat.plan} /></div>
    {/if}
    {#if chat?.queue.items.length}
      <ChatQueue
        queue={chat.queue}
        running={chat.turn.running}
        disabled={!!blocked}
        {actions}
        onerror={(message) => (error = message)}
      />
    {/if}
    {#if location && (request?.kind === "permission" || request?.kind === "form")}<ChatLocation
        workspace={location.workspace}
        cwd={location.cwd}
      />{/if}
    {#if request?.kind === "permission" || request?.kind === "form"}
      <div class="max-h-[50dvh] overflow-y-auto overscroll-contain">
        {#if request.kind === "permission"}
          <PermissionPrompt
            {request}
            tool={requestTool}
            disabled={!!blocked || answering}
            {active}
            {visible}
            onanswer={(reply) => answer(request.requestId, reply)}
          />
        {:else}
          {#key request.requestId}
            <FormPrompt
              {request}
              disabled={!!blocked || answering}
              onanswer={(reply) => answer(request.requestId, reply)}
            />
          {/key}
        {/if}
      </div>
    {:else if chat}
      <ChatComposer
        bind:this={composer}
        {draft}
        {drafts}
        {chat}
        entries={model.entries}
        {uploads}
        {location}
        unavailable={blocked}
        {uploadUnavailable}
        {actions}
        onerror={(message) => (error = message)}
        {quickMenu}
      />
    {/if}
  </div>
</FileDropZone>
