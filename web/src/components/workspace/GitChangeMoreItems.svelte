<script lang="ts">
  import IconBoxSeam from "~icons/tabler/box-seam";
  import IconDownload from "~icons/tabler/download";
  import IconFolderSymlink from "~icons/tabler/folder-symlink";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import { m } from "$lib/paraglide/messages.js";
  import type { GitWorkingChange } from "../../contracts/git-workbench-schemas";
  import type {
    GitChangelistTools,
    GitPatchTools,
  } from "../../domains/workspace/git-change-tools";
  import { isWorktreeChange } from "../../domains/workspace/git-changelists-model";

  let {
    items,
    busy = false,
    shelve = true,
    patchTools,
    changelists,
    onDone,
  }: {
    items: readonly GitWorkingChange[];
    busy?: boolean;
    /** False where shelving already has its own button. */
    shelve?: boolean;
    patchTools?: GitPatchTools;
    changelists?: GitChangelistTools;
    onDone?: () => void;
  } = $props();

  const ids = $derived(items.map((item) => item.id));
  // Both names of a rename move together, so the file stays in its list
  // whether or not the rename is staged.
  const paths = $derived([
    ...new Set(
      items.flatMap((item) =>
        item.oldPath ? [item.path, item.oldPath] : [item.path],
      ),
    ),
  ]);
</script>

{#if patchTools}
  {#if shelve && items.every(isWorktreeChange)}
    <DropdownMenu.Item
      disabled={busy}
      onSelect={() => patchTools.shelveFiles(ids)}
    >
      <IconBoxSeam aria-hidden="true" />{m.s7_shelf_shelve_item()}
    </DropdownMenu.Item>
  {/if}
  <DropdownMenu.Item
    disabled={busy}
    onSelect={() => patchTools.exportFiles(ids)}
  >
    <IconDownload aria-hidden="true" />{m.s7_patch_export_btn()}
  </DropdownMenu.Item>
{/if}
{#if changelists}
  <DropdownMenu.Item
    disabled={changelists.saving}
    onSelect={() => {
      changelists.openMove(paths);
      onDone?.();
    }}
  >
    <IconFolderSymlink aria-hidden="true" />{m.s7_changelist_move_item()}
  </DropdownMenu.Item>
{/if}
