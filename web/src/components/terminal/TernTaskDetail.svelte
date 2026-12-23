<script lang="ts">
  import type { Snippet } from "svelte";
  import IconMaximize from "~icons/tabler/maximize";
  import { Button } from "$lib/components/ui/button";
  import * as Dialog from "$lib/components/ui/dialog";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import { m } from "$lib/paraglide/messages.js";
  import {
    fields,
    label,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import type { TernView } from "./tern-view";
  import TernElapsed from "./TernElapsed.svelte";
  import TernIcon from "./TernIcon.svelte";
  import TernShell from "./TernShell.svelte";
  import TernTaskOutput from "./TernTaskOutput.svelte";

  let {
    node,
    run,
    title,
    view,
    tree,
  }: {
    node: TernNode;
    run: TernNode;
    title: string;
    view: TernView;
    tree: Snippet<[TernNode]>;
  } = $props();

  let open = $state(false);
  let trigger = $state<HTMLButtonElement | null>(null);
  let popup = $state<HTMLDivElement | null>(null);
  const parts = $derived(
    run.children.filter((part) => !part.props.hidden && !part.props.folded),
  );
  const shell = $derived(parts.find((part) => part.kind === "shell"));
  const presentation = $derived(fields(shell?.props.presentation));
  const output = $derived(
    parts.find((part) => part.props.role === "omp.tool.bash.output"),
  );
  const sourceLabel = $derived(
    parts.find((part) => part.props.role === "omp.tool.bash.source"),
  );
  const foot = $derived(
    parts.find((part) => part.props.role === "omp.run.foot"),
  );
  const text = $derived(
    label(output ? output.props.text : presentation.output),
  );
  const live = $derived(
    !view.current?.closed &&
      (node.props.status === "running" || presentation.running === true),
  );
</script>

{#if live || open}
  <Button
    bind:ref={trigger}
    variant="ghost"
    size="icon-touch-sm"
    title={m.tern_task_expand()}
    aria-label={m.tern_task_expand()}
    aria-haspopup="dialog"
    onclick={() => (open = true)}
  >
    <IconMaximize aria-hidden="true" />
  </Button>
  <Dialog.Root bind:open>
    <Dialog.Content
      bind:ref={popup}
      class="flex flex-col overflow-hidden sm:max-w-4xl"
      onCloseAutoFocus={(event) => view.restoreFocus(event, trigger, popup)}
    >
      <Dialog.Header>
        <Dialog.Title>
          <span class="flex min-w-0 items-center gap-2">
            <TernIcon name="bash" />
            <span class="min-w-0 truncate" {title}>{title}</span>
            {#if !foot && typeof node.props.age === "number"}
              <TernElapsed
                {node}
                active={view.active && live}
                age={node.props.age}
                stopped={node.props.took}
              />
            {/if}
          </span>
        </Dialog.Title>
        <Dialog.Description class="sr-only"
          >{m.tern_task_expand()}</Dialog.Description
        >
      </Dialog.Header>
      <ScrollArea viewportClasses="overscroll-contain">
        <div class="flex min-w-0 flex-col gap-2">
          {#each parts as part (part)}
            {#if part === shell}
              <TernShell node={part} detail />
            {:else if part.props.role === "omp.tool.bash.command"}
              {@render tree(part)}
            {/if}
          {/each}
          {#if text}
            <TernTaskOutput {text} {live} count>
              {#snippet source()}
                {#if sourceLabel}{@render tree(sourceLabel)}{/if}
              {/snippet}
            </TernTaskOutput>
          {:else if sourceLabel}
            {@render tree(sourceLabel)}
          {/if}
          {#if foot}{@render tree(foot)}{/if}
        </div>
      </ScrollArea>
    </Dialog.Content>
  </Dialog.Root>
{/if}
