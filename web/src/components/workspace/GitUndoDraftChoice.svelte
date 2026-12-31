<script lang="ts">
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import { m } from "$lib/paraglide/messages.js";
  import type {
    GitResetPreview,
    GitUndoDraftAction,
  } from "../../contracts/schemas";
  import { joinCommitMessageDraft } from "../../domains/workspace/git-commit-draft-model";
  import GitResetChoiceList from "./GitResetChoiceList.svelte";

  let {
    draft,
    value,
    disabled = false,
    onChange,
  }: {
    draft: NonNullable<GitResetPreview["draft"]>;
    value: GitUndoDraftAction | undefined;
    disabled?: boolean;
    onChange: (next: GitUndoDraftAction) => void;
  } = $props();

  const messages = $derived([
    {
      label: m.s6_undo_draft_current(),
      text: joinCommitMessageDraft(draft.currentSubject, draft.currentBody),
    },
    { label: m.s6_undo_message_label(), text: draft.message },
  ]);
  const choices = $derived([
    {
      value: "keep" as const,
      title: m.s6_undo_draft_keep(),
      description: m.s6_undo_draft_keep_desc(),
    },
    {
      value: "merge" as const,
      title: m.s6_undo_draft_merge(),
      description: m.s6_undo_draft_merge_desc(),
    },
    {
      value: "replace" as const,
      title: m.s6_undo_draft_replace(),
      description: m.s6_undo_draft_replace_desc(),
    },
  ]);
</script>

<section
  class="min-w-0 space-y-2"
  aria-label={m.s6_undo_draft_heading()}
  data-testid="git-undo-draft-choice"
>
  <h4 class="text-xs font-medium">{m.s6_undo_draft_heading()}</h4>
  <div class="grid gap-2 sm:grid-cols-2">
    {#each messages as message (message.label)}
      <div class="min-w-0 space-y-1 surface-inset p-2 text-xs">
        <p class="font-medium">{message.label}</p>
        <ScrollArea
          viewportClasses="max-h-24"
          viewportProps={{ tabindex: 0, "aria-label": message.label }}
        >
          <p class="whitespace-pre-wrap wrap-anywhere text-muted-foreground">
            {message.text}
          </p>
        </ScrollArea>
      </div>
    {/each}
  </div>
  <GitResetChoiceList
    label={m.s6_undo_draft_heading()}
    {value}
    {choices}
    {disabled}
    {onChange}
  />
</section>
