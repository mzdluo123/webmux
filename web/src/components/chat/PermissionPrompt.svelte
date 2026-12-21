<script lang="ts">
  import IconShieldQuestion from "~icons/tabler/shield-question";
  import { ListButton } from "$lib/components/ui/list-button";
  import { m } from "$lib/paraglide/messages.js";
  import type { RequestAnswer } from "../../platform/chat-api";
  import type { ToolEntry } from "../../domains/chat/chat-model";
  import type { ChatRequest } from "../../contracts/schemas";

  // A permission request docked where the input was: the agent's own options
  // as numbered choices (keys 1–9 pick one). The first answer from any
  // device wins; the request closes everywhere through the next state.
  let {
    request,
    tool,
    disabled,
    active = true,
    visible = true,
    onanswer,
  }: {
    request: ChatRequest;
    tool: ToolEntry | undefined;
    disabled: boolean;
    active?: boolean;
    visible?: boolean;
    onanswer: (answer: RequestAnswer) => void;
  } = $props();
  const options = $derived(request.options ?? []);
  const title = $derived(
    request.title || tool?.title || m.s3_perm_agent_request(),
  );
  function shortcut(event: KeyboardEvent) {
    const option = options[Number(event.key) - 1];
    const target = event.target;
    if (
      !option ||
      disabled ||
      !active ||
      !visible ||
      event.defaultPrevented ||
      event.repeat ||
      event.isComposing ||
      event.ctrlKey ||
      event.metaKey ||
      event.altKey ||
      (target instanceof HTMLElement &&
        (target.isContentEditable ||
          target.closest(
            'input, textarea, select, [contenteditable="true"], .xterm, [role="dialog"]',
          ))) ||
      document.querySelector(
        '[role="dialog"][data-state="open"], dialog[open], [data-modal][data-state="open"]',
      )
    )
      return;
    event.preventDefault();
    onanswer({ outcome: "selected", optionId: option.optionId });
  }
</script>

<svelte:window onkeydown={shortcut} />

<section
  class="space-y-3 rounded-lg border border-destructive/40 bg-destructive-soft p-3"
  aria-label={m.s3_waiting_permission()}
>
  <div class="space-y-1.5">
    <p class="flex items-center gap-1.5 text-sm font-medium">
      <IconShieldQuestion
        class="size-4 shrink-0 text-destructive"
        aria-hidden="true"
      />
      {m.s3_waiting_permission()}
    </p>
    <p
      class={tool?.kind === "execute"
        ? "rounded-md bg-layer px-3 py-2 font-mono text-xs break-all whitespace-pre-wrap"
        : "text-sm break-words"}
    >
      {title}
    </p>
  </div>
  <ol class="space-y-1">
    {#each options as option, i (option.optionId)}
      <li>
        <ListButton
          variant="option"
          {disabled}
          aria-keyshortcuts={i < 9 ? String(i + 1) : undefined}
          onclick={() =>
            onanswer({ outcome: "selected", optionId: option.optionId })}
        >
          <span class="flex min-w-0 items-center gap-3">
            <span
              class="flex size-5 shrink-0 items-center justify-center rounded-sm bg-layer text-xs text-body tabular-nums"
              aria-hidden="true">{i + 1}</span
            >
            <span
              class={option.kind.startsWith("reject")
                ? "text-sm text-destructive"
                : "text-sm"}>{option.name}</span
            >
          </span>
        </ListButton>
      </li>
    {/each}
  </ol>
</section>
