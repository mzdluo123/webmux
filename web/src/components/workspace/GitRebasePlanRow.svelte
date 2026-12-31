<script lang="ts">
  import IconArrowDown from "~icons/tabler/arrow-down";
  import IconArrowUp from "~icons/tabler/arrow-up";
  import { Badge } from "$lib/components/ui/badge";
  import { Button } from "$lib/components/ui/button";
  import { Label } from "$lib/components/ui/label";
  import * as NativeSelect from "$lib/components/ui/native-select";
  import { Textarea } from "$lib/components/ui/textarea";
  import { m } from "$lib/paraglide/messages.js";
  import type { GitRebasePlanAction } from "../../contracts/schemas";
  import { relativeTime } from "../../domains/workspace/commit-choices";
  import {
    melts,
    type reviewRebasePlan,
  } from "../../domains/workspace/git-rebase-plan-model";

  let {
    line,
    position,
    total,
    disabled = false,
    onMove,
    onAction,
    onMessage,
  }: {
    line: ReturnType<typeof reviewRebasePlan>["lines"][number];
    position: number;
    total: number;
    disabled?: boolean;
    onMove: (offset: -1 | 1) => void;
    onAction: (action: GitRebasePlanAction) => void;
    onMessage: (message: string) => void;
  } = $props();

  const uid = $props.id();
  const short = $derived(line.commit.hash.slice(0, 7));
  const dropped = $derived(line.action === "drop");
  const actions: { value: GitRebasePlanAction; label: () => string }[] = [
    { value: "pick", label: () => m.s6_plan_action_pick() },
    { value: "reword", label: () => m.s6_plan_action_reword() },
    { value: "squash", label: () => m.s6_plan_action_squash() },
    { value: "fixup", label: () => m.s6_plan_action_fixup() },
    { value: "drop", label: () => m.s6_plan_action_drop() },
  ];
</script>

<li
  class={melts(line.action)
    ? "min-w-0 space-y-2 py-3 pr-3 pl-6 sm:pl-8"
    : "min-w-0 space-y-2 p-3"}
  data-plan-commit={line.commit.hash}
>
  <div class="flex min-w-0 items-center gap-2">
    <NativeSelect.Root
      class="w-36 min-w-24"
      aria-label={m.s6_plan_action_label({ short })}
      value={line.action}
      {disabled}
      onchange={(event) =>
        onAction(event.currentTarget.value as GitRebasePlanAction)}
    >
      {#each actions as action (action.value)}
        <NativeSelect.Option value={action.value}
          >{action.label()}</NativeSelect.Option
        >
      {/each}
    </NativeSelect.Root>
    <span
      class="min-w-0 flex-1 truncate font-mono text-xs text-muted-foreground"
      title={line.commit.hash}>{short}</span
    >
    <Button
      size="icon"
      variant="ghost"
      aria-label={m.s6_plan_move_up({ short })}
      title={m.s6_plan_move_up({ short })}
      disabled={disabled || position === 1}
      onclick={() => onMove(-1)}
      data-plan-move="-1"
    >
      <IconArrowUp aria-hidden="true" />
    </Button>
    <Button
      size="icon"
      variant="ghost"
      aria-label={m.s6_plan_move_down({ short })}
      title={m.s6_plan_move_down({ short })}
      disabled={disabled || position === total}
      onclick={() => onMove(1)}
      data-plan-move="1"
    >
      <IconArrowDown aria-hidden="true" />
    </Button>
  </div>

  <div class="min-w-0 space-y-0.5">
    <p
      class={dropped
        ? "text-sm wrap-anywhere text-muted-foreground line-through"
        : "text-sm wrap-anywhere"}
    >
      {line.commit.subject || m.s8_untitled_commit()}
    </p>
    <p class="text-xs wrap-anywhere text-muted-foreground">
      {line.commit.authorName} · {relativeTime(line.commit.authoredAt)}
      {#if line.commit.pushed}
        <Badge variant="warning" class="ml-1">{m.s6_reset_pushed_badge()}</Badge
        >
      {/if}
      {#if line.commit.empty}
        <Badge variant="outline" class="ml-1">{m.s6_plan_empty_badge()}</Badge>
      {/if}
    </p>
    {#if line.target}
      <p class="text-xs wrap-anywhere text-muted-foreground">
        {line.action === "squash"
          ? m.s6_plan_melts_squash({
              short: line.target.hash.slice(0, 7),
              subject: line.target.subject,
            })
          : m.s6_plan_melts_fixup({
              short: line.target.hash.slice(0, 7),
              subject: line.target.subject,
            })}
      </p>
    {/if}
    {#if line.problem === "no_target"}
      <p class="text-xs text-destructive" role="alert">
        {m.s6_plan_problem_no_target()}
      </p>
    {/if}
  </div>

  {#if line.newMessage !== undefined}
    <div class="space-y-1.5">
      <Label for={`${uid}-message`}>{m.s6_plan_message_label()}</Label>
      <Textarea
        id={`${uid}-message`}
        value={line.newMessage}
        rows={3}
        {disabled}
        aria-label={m.s6_plan_message_name({ short })}
        aria-invalid={line.problem === "blank_message"}
        aria-describedby={line.problem === "blank_message" ||
        line.commit.messageLossy
          ? `${uid}-note`
          : undefined}
        oninput={(event) => onMessage(event.currentTarget.value)}
      />
      {#if line.problem === "blank_message"}
        <p id={`${uid}-note`} class="text-xs text-destructive">
          {m.s6_plan_problem_blank_message()}
        </p>
      {:else if line.commit.messageLossy}
        <p id={`${uid}-note`} class="text-xs text-muted-foreground">
          {m.s6_plan_message_lossy()}
        </p>
      {/if}
    </div>
  {/if}
</li>
