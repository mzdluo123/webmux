<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import type { ChatRequest } from "../../contracts/schemas";
  import type { ToolEntry, WorkStep } from "../../domains/chat/chat-model";
  import type { ChatCodeLinkHandler } from "../../domains/code/markdown-link";
  import ChatDisclosure from "./ChatDisclosure.svelte";
  import ToolDetails from "./ToolDetails.svelte";
  import ToolRow from "./ToolRow.svelte";
  import ToolSummary from "./ToolSummary.svelte";

  // A run of the agent's work (thinking and tool calls) folded into one row.
  // The collapsed row shows the latest tool call, so its spinner is the live
  // progress indicator; a call that waits for permission takes its place so it
  // is never hidden. A run without tool calls shows "已思考". Opening the row
  // lists every step in order, each with its own details. A run of one tool
  // call opens straight to that call's details.
  let {
    steps,
    waiting,
    onreview,
    onopenlocation,
  }: {
    steps: readonly WorkStep[];
    /** Tool calls with a request waiting for an answer. */
    waiting: readonly { id: string; kind: ChatRequest["kind"] }[];
    /** Opens a changed file in the code panel. */
    onreview?: (path: string) => void;
    /** Opens a referenced code file or line in the code panel. */
    onopenlocation?: ChatCodeLinkHandler;
  } = $props();

  const calls = $derived(
    steps.filter((step): step is ToolEntry => step.type === "tool"),
  );
  const shown = $derived(
    calls.find((call) => waiting.some((item) => item.id === call.id)) ??
      calls.at(-1),
  );
  const shownWaitingKind = $derived(
    shown ? waiting.find((item) => item.id === shown.id)?.kind : undefined,
  );
  const only = $derived(steps.length === 1 ? steps[0] : undefined);
</script>

{#if steps.length}
  <div
    class="min-w-0"
    data-tool-call={only?.type === "tool" ? only.id : undefined}
    data-tool-group={steps[0]?.id}
  >
    <ChatDisclosure>
      {#snippet summary()}
        {#if shown}
          <ToolSummary
            tool={shown}
            waiting={!!shownWaitingKind}
            waitingKind={shownWaitingKind}
          />
          {#if calls.length > 1}
            <span class="shrink-0 text-xs tabular-nums @max-xs:hidden"
              >{m.s3_tool_group_steps({ count: String(calls.length) })}</span
            >
          {/if}
        {:else}
          <span class="min-w-0 flex-1 truncate">{m.s3_tool_thought()}</span>
        {/if}
      {/snippet}
      {#if only?.type === "tool"}
        <ToolDetails tool={only} {onreview} {onopenlocation} />
      {:else if only}
        <p class="break-words whitespace-pre-wrap text-body">{only.text}</p>
      {:else}
        {#each steps as step (step.id)}
          {#if step.type === "tool"}
            <ToolRow
              tool={step}
              waiting={!!waiting.find((item) => item.id === step.id)}
              waitingKind={waiting.find((item) => item.id === step.id)?.kind}
              {onreview}
              {onopenlocation}
            />
          {:else}
            <ChatDisclosure>
              {#snippet summary()}{m.s3_tool_thought()}{/snippet}
              <p class="break-words whitespace-pre-wrap text-body">
                {step.text}
              </p>
            </ChatDisclosure>
          {/if}
        {/each}
      {/if}
    </ChatDisclosure>
  </div>
{/if}
