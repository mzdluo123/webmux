<script lang="ts">
  import IconFolderPlus from "~icons/tabler/folder-plus";
  import { Button } from "$lib/components/ui/button";
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import { Input } from "$lib/components/ui/input";
  import { Label } from "$lib/components/ui/label";
  import { ListButton } from "$lib/components/ui/list-button";
  import { ResponsiveDialog } from "$lib/components/ui/responsive-dialog";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import { m } from "$lib/paraglide/messages.js";
  import type { GitChangelist } from "../../contracts/schemas";
  import GitDialogFooter from "./GitDialogFooter.svelte";

  let {
    kind,
    name,
    lists,
    submitting = false,
    dialogError = "",
    onNameChange,
    onMove,
    onNewList,
    onConfirm,
    onClose,
  }: {
    kind: "create" | "rename" | "delete" | "move";
    name: string;
    lists: readonly GitChangelist[];
    submitting?: boolean;
    dialogError?: string;
    onNameChange: (name: string) => void;
    onMove: (listId: string | null) => void;
    onNewList: () => void;
    onConfirm: () => void;
    onClose: () => void;
  } = $props();

  const title = $derived(
    kind === "create"
      ? m.s7_changelist_create_title()
      : kind === "rename"
        ? m.s7_changelist_rename_title()
        : kind === "move"
          ? m.s7_changelist_move_title()
          : m.s7_changelist_delete_title({ name }),
  );
  const description = $derived(
    kind === "delete"
      ? m.s7_changelist_delete_desc()
      : m.s7_changelist_scope_note(),
  );
  const confirmLabel = $derived(
    kind === "create"
      ? m.s7_changelist_create_confirm()
      : kind === "rename"
        ? m.s7_changelist_rename_confirm()
        : m.s7_changelist_delete_confirm(),
  );
</script>

{#snippet target(id: string | null, label: string)}
  <ListButton
    variant="compact-row"
    disabled={submitting}
    onclick={() => onMove(id)}
  >
    <span class="min-w-0 flex-1 truncate" title={label}>{label}</span>
  </ListButton>
{/snippet}

<ResponsiveDialog
  {title}
  {description}
  drawerDescription={description}
  busy={submitting}
  class="sm:max-w-md"
  onclose={onClose}
>
  {#if kind === "move"}
    <div class="space-y-3" data-testid="git-changelist-move-dialog">
      <div class="rounded-sm border">
        <ScrollArea viewportClasses="max-h-60">
          <div class="space-y-0.5 p-1">
            {#each lists as list (list.id)}
              {@render target(list.id, list.name)}
            {/each}
            {@render target(null, m.s7_changelist_ungrouped())}
          </div>
        </ScrollArea>
      </div>
      {#if dialogError}
        <InlineNotice tone="danger">{dialogError}</InlineNotice>
      {/if}
      <div class="flex flex-wrap justify-end gap-2">
        <Button variant="outline" disabled={submitting} onclick={onClose}>
          {m.s6_cancel()}
        </Button>
        <Button variant="outline" disabled={submitting} onclick={onNewList}>
          <IconFolderPlus aria-hidden="true" />
          {m.s7_changelist_create_btn()}
        </Button>
      </div>
    </div>
  {:else}
    <form
      class="space-y-3"
      data-testid="git-changelist-dialog"
      onsubmit={(event) => {
        event.preventDefault();
        if (name.trim() && !submitting) onConfirm();
      }}
    >
      {#if kind !== "delete"}
        <div class="space-y-1.5">
          <Label for="git-changelist-name">{m.s7_changelist_name_label()}</Label
          >
          <Input
            id="git-changelist-name"
            value={name}
            maxlength={80}
            disabled={submitting}
            oninput={(event) => onNameChange(event.currentTarget.value)}
          />
        </div>
      {/if}
      <GitDialogFooter
        {dialogError}
        {submitting}
        canConfirm={name.trim() !== ""}
        {confirmLabel}
        confirmVariant={kind === "delete" ? "destructive" : "default"}
        confirmTestId="git-changelist-confirm"
        {onConfirm}
        {onClose}
      />
    </form>
  {/if}
</ResponsiveDialog>
