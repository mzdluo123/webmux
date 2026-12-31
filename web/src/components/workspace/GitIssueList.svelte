<script lang="ts">
  import type { GitIssue } from "../../contracts/git-workbench-schemas";
  import { InlineNotice } from "$lib/components/ui/inline-notice";

  let {
    blockers = [],
    warnings = [],
  }: {
    blockers?: readonly GitIssue[];
    warnings?: readonly GitIssue[];
  } = $props();
</script>

{#each blockers as blocker (`${blocker.code}:${blocker.message}`)}
  <InlineNotice tone="danger">{blocker.message}</InlineNotice>
{/each}

{#each warnings as warning (`${warning.code}:${warning.message}`)}
  <InlineNotice tone="warning">{warning.message}</InlineNotice>
{/each}
