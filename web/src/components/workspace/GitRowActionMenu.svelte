<script lang="ts">
  import type { Snippet } from "svelte";
  import IconDots from "~icons/tabler/dots";
  import { Button } from "$lib/components/ui/button";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import { ListButton } from "$lib/components/ui/list-button";

  let {
    label,
    inline = false,
    open = $bindable(false),
    children,
  }: {
    label: string;
    /** Takes its own place in a toolbar instead of the end of a file row. */
    inline?: boolean;
    open?: boolean;
    children: Snippet;
  } = $props();
</script>

<DropdownMenu.Root bind:open>
  <DropdownMenu.Trigger>
    {#snippet child({ props })}
      {#if inline}
        <Button
          {...props}
          size="icon-sm"
          variant="ghost"
          aria-label={label}
          title={label}
        >
          <IconDots aria-hidden="true" />
        </Button>
      {:else}
        <ListButton
          {...props}
          variant="file-tree-action"
          class="max-sm:my-auto max-sm:max-h-(--control-touch-compact)"
          aria-label={label}
          title={label}
        >
          <IconDots aria-hidden="true" />
        </ListButton>
      {/if}
    {/snippet}
  </DropdownMenu.Trigger>
  <DropdownMenu.Content
    align="end"
    class="w-max max-w-(--bits-dropdown-menu-content-available-width)"
  >
    {@render children()}
  </DropdownMenu.Content>
</DropdownMenu.Root>
