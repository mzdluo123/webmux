<script lang="ts">
  import IconUsers from "~icons/tabler/users";
  import { Button } from "$lib/components/ui/button";
  import {
    label,
    type Props,
  } from "../../../hooks/terminal/tern-document.svelte";
  import { keycaps } from "../../../domains/terminal/tern-keys";
  import TernIcon from "../TernIcon.svelte";
  import TernText from "../TernText.svelte";

  let {
    actions,
    disabled,
    act,
  }: { actions: Props[]; disabled: boolean; act: (id: unknown) => void } =
    $props();
</script>

{#each actions as action (action)}
  {#if !action.hidden && action.id !== "close"}
    {@const keys = keycaps(action.keys).join(" ")}
    {@const name = label(action.label ?? action.id)}
    <Button
      size="sm-touch"
      variant={action.primary ? "default" : "outline"}
      aria-label={name}
      aria-pressed={typeof action.on === "boolean" ? action.on : undefined}
      title={label(action.disabled) || label(action.title) || name}
      disabled={disabled || !!action.disabled}
      onclick={() => act(action.id)}
    >
      {#if action.icon === "users"}<IconUsers
          aria-hidden="true"
        />{:else if action.icon}<TernIcon name={label(action.icon)} />{/if}
      <TernText value={action.label ?? action.id} />
      {#if keys}<kbd class="hidden text-xs opacity-75 @3xl:inline">{keys}</kbd
        >{/if}
    </Button>
  {/if}
{/each}
