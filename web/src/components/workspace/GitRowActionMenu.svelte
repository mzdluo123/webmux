<script lang="ts">
  import type { Snippet } from "svelte";
  import IconDots from "~icons/tabler/dots";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import { ListButton } from "$lib/components/ui/list-button";

  let {
    label,
    open = $bindable(false),
    children,
  }: {
    label: string;
    open?: boolean;
    children: Snippet;
  } = $props();
</script>

<DropdownMenu.Root bind:open>
  <DropdownMenu.Trigger>
    {#snippet child({ props })}
      <ListButton
        {...props}
        variant="file-tree-action"
        class="max-sm:my-auto max-sm:max-h-(--control-touch-compact)"
        aria-label={label}
        title={label}
      >
        <IconDots aria-hidden="true" />
      </ListButton>
    {/snippet}
  </DropdownMenu.Trigger>
  <DropdownMenu.Content
    align="end"
    class="w-max max-w-(--bits-dropdown-menu-content-available-width)"
  >
    {@render children()}
  </DropdownMenu.Content>
</DropdownMenu.Root>
