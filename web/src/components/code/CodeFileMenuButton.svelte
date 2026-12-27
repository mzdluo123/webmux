<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import { ListButton } from "$lib/components/ui/list-button";
  import IconDots from "~icons/tabler/dots";
  import type { FileTarget } from "../../domains/code/code-file-actions";
  import type { FileMenu } from "../../hooks/code/file-menu-rows";

  let { node, menu }: { node: FileTarget; menu: FileMenu } = $props();
</script>

<ListButton
  variant="file-tree-action"
  tabindex={-1}
  aria-label={m.s5_file_actions_for({ name: node.name })}
  title={m.s5_more_actions()}
  onclick={(event) => {
    const button = event.currentTarget;
    const row =
      button.parentElement?.querySelector<HTMLElement>("[data-file-entry]") ??
      button;
    menu(node, button, row);
  }}><IconDots aria-hidden="true" /></ListButton
>
