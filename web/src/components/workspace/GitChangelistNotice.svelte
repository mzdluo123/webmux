<script lang="ts">
  import IconFolderPlus from "~icons/tabler/folder-plus";
  import { Button } from "$lib/components/ui/button";
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import { m } from "$lib/paraglide/messages.js";
  import type { GitChangelistTools } from "../../domains/workspace/git-change-tools";
  import type { GitChangeSection } from "../../domains/workspace/git-changelists-model";

  let {
    changelists,
    sections,
  }: {
    changelists: GitChangelistTools;
    sections: readonly GitChangeSection[];
  } = $props();

  const staged = $derived(
    sections.flatMap((section) => {
      const count = section.items.filter(
        (item) => item.group === "staged",
      ).length;
      return count > 0 ? [count] : [];
    }),
  );
</script>

<div class="p-2 pb-0" data-testid="git-changelist-notice">
  <InlineNotice tone="info">
    {staged.length > 1
      ? m.s7_changelist_staged_spread({
          count: staged.reduce((total, count) => total + count, 0),
          groups: staged.length,
        })
      : m.s7_changelist_scope_note()}
    {#snippet actions()}
      <Button
        size="sm"
        variant="outline"
        disabled={changelists.saving}
        onclick={() => changelists.openCreate()}
      >
        <IconFolderPlus aria-hidden="true" />
        {m.s7_changelist_create_btn()}
      </Button>
    {/snippet}
  </InlineNotice>
</div>
