<script lang="ts">
  import { Badge } from "$lib/components/ui/badge";
  import { m } from "$lib/paraglide/messages.js";
  import { relativeTime } from "../../domains/workspace/commit-choices";
  import type { Commit } from "../../contracts/schemas";

  // The commits a branch flow moves, pushes or would leave unreferenced:
  // the first ones of the range (at most 20) and how many more there are.
  // Commits marked as pushed carry a badge.
  let {
    title,
    commits,
  }: {
    title: string;
    commits: { total: number; items: (Commit & { pushed?: boolean })[] };
  } = $props();
  const more = $derived(commits.total - commits.items.length);
</script>

<section class="min-w-0 space-y-1.5" aria-label={title}>
  <h4 class="text-xs font-medium">
    {title}<span class="ml-1 text-muted-foreground tabular-nums"
      >{m.s8_commit_count_parens({ count: String(commits.total) })}</span
    >
  </h4>
  {#if commits.items.length}
    <ul class="space-y-1 text-xs">
      {#each commits.items as commit (commit.hash)}
        <li
          class="grid grid-cols-[auto_minmax(0,1fr)] gap-x-2"
          title={commit.hash}
        >
          <span class="font-mono text-muted-foreground"
            >{commit.hash.slice(0, 8)}</span
          >
          <span class="min-w-0 break-all"
            >{#if commit.pushed}<Badge variant="warning" class="mr-1"
                >{m.s6_reset_pushed_badge()}</Badge
              >{/if}{commit.subject || m.s8_untitled_commit()}<span
              class="text-muted-foreground"
            >
              · {commit.author} · {relativeTime(commit.committedAt)}</span
            ></span
          >
        </li>
      {/each}
    </ul>
  {/if}
  {#if more > 0}
    <p class="text-xs text-muted-foreground">
      {m.s8_more_commits_unlisted({ count: String(more) })}
    </p>
  {/if}
</section>
