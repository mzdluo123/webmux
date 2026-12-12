<script lang="ts">
  import type { Snippet } from "svelte";
  import IconArrowDown from "~icons/tabler/arrow-down";
  import IconArrowUp from "~icons/tabler/arrow-up";
  import IconArchive from "~icons/tabler/archive";
  import IconChevronDown from "~icons/tabler/chevron-down";
  import IconCloudDownload from "~icons/tabler/cloud-download";
  import IconDots from "~icons/tabler/dots";
  import IconGitMerge from "~icons/tabler/git-merge";
  import IconGitBranch from "~icons/tabler/git-branch";
  import IconLoader from "~icons/tabler/loader-2";
  import IconTag from "~icons/tabler/tag";
  import { Button } from "$lib/components/ui/button";
  import * as Menu from "$lib/components/ui/dropdown-menu";
  import { m } from "$lib/paraglide/messages.js";
  import type { GitWorktreeContext } from "../../contracts/git-workbench-schemas";

  let {
    context,
    repoAvailable,
    fetching,
    syncDisabledReason,
    operations,
    onFetch,
    onUpdate,
    onPush,
    onIntegrate,
    onShowCommits,
    onStash,
    onCreateTag,
  }: {
    context: GitWorktreeContext;
    repoAvailable: boolean;
    fetching: boolean;
    syncDisabledReason?: string;
    operations?: Snippet;
    onFetch: () => void;
    onUpdate: () => void;
    onPush: () => void;
    onIntegrate?: (method: "merge" | "rebase", upstream: string) => void;
    onShowCommits?: (scope: "incoming" | "to-push") => void;
    onStash?: () => void;
    onCreateTag?: () => void;
  } = $props();

  const upstream = $derived(context.upstreamGone ? null : context.upstream);
  const updateReason = $derived(
    syncDisabledReason ??
      (context.upstreamGone
        ? m.s6_history_status_upstream_gone()
        : !upstream
          ? m.s7_upstream_none_detail()
          : undefined),
  );
  const pushLabel = $derived(
    !syncDisabledReason && !upstream
      ? m.s7_publish_ellipsis_btn()
      : m.s7_push_ellipsis_btn(),
  );
  const hasCounts = $derived(
    Boolean(
      onShowCommits && !updateReason && (context.ahead || context.behind),
    ),
  );
  const counts = $derived([
    {
      scope: "incoming",
      label: m.s6_filter_scope_incoming(),
      icon: IconArrowDown,
      count: context.behind,
    },
    {
      scope: "to-push",
      label: m.s6_filter_scope_to_push(),
      icon: IconArrowUp,
      count: context.ahead,
    },
  ] as const);
</script>

{#snippet fetchIcon()}
  {#if fetching}<IconLoader
      class="motion-safe:animate-spin"
      aria-hidden="true"
    />{:else}<IconCloudDownload aria-hidden="true" />{/if}
{/snippet}

{#snippet updateItems()}
  <Menu.Item
    disabled={Boolean(updateReason)}
    title={updateReason}
    onSelect={onUpdate}
  >
    <IconArrowDown aria-hidden="true" />{m.s7_op_kind_fast_forward()}
  </Menu.Item>
  {#if upstream && onIntegrate && !syncDisabledReason}
    {@const target = upstream}
    <Menu.Item onSelect={() => onIntegrate?.("merge", target)}>
      <IconGitMerge aria-hidden="true" /><span class="min-w-0 wrap-anywhere"
        >{m.s7_branch_action_merge_upstream({ upstream: target })}</span
      >
    </Menu.Item>
    <Menu.Item onSelect={() => onIntegrate?.("rebase", target)}>
      <IconGitBranch aria-hidden="true" /><span class="min-w-0 wrap-anywhere"
        >{m.s7_branch_action_rebase_upstream({ upstream: target })}</span
      >
    </Menu.Item>
  {/if}
{/snippet}

{#if hasCounts}
  <div class="hidden shrink-0 items-center lg:flex">
    {#each counts as item (item.scope)}
      {#if item.count > 0}
        <Button
          variant="quiet"
          size="sm"
          aria-label={`${item.label} ${item.count}`}
          title={item.label}
          onclick={() => onShowCommits?.(item.scope)}
        >
          <item.icon aria-hidden="true" />{item.count}
        </Button>
      {/if}
    {/each}
  </div>
{/if}
<div class="ml-auto flex shrink-0 items-center gap-0.5">
  <div class="hidden items-center md:flex">
    <Button
      variant="ghost"
      size="sm"
      disabled={!repoAvailable || fetching}
      aria-label={m.s7_op_kind_fetch()}
      title={m.s7_op_kind_fetch()}
      onclick={onFetch}
    >
      {@render fetchIcon()}<span class="max-lg:hidden"
        >{m.s7_op_kind_fetch()}</span
      >
    </Button>
    <Menu.Root>
      <Menu.Trigger>
        {#snippet child({ props })}
          <Button
            {...props}
            variant="ghost"
            size="sm"
            disabled={Boolean(updateReason)}
            title={updateReason ?? m.s7_topbar_update()}
            aria-label={m.s7_topbar_update()}
          >
            <IconArrowDown aria-hidden="true" /><span class="max-lg:hidden"
              >{m.s7_topbar_update()}</span
            ><IconChevronDown aria-hidden="true" />
          </Button>
        {/snippet}
      </Menu.Trigger>
      <Menu.Content
        align="end"
        class="w-max max-w-(--bits-dropdown-menu-content-available-width)"
        >{@render updateItems()}</Menu.Content
      >
    </Menu.Root>
    <Button
      variant="ghost"
      size="sm"
      disabled={Boolean(syncDisabledReason)}
      title={syncDisabledReason ?? pushLabel}
      aria-label={pushLabel}
      onclick={onPush}
    >
      <IconArrowUp aria-hidden="true" /><span class="max-lg:hidden"
        >{pushLabel}</span
      >
    </Button>
  </div>
  {@render operations?.()}
  <Menu.Root>
    <Menu.Trigger>
      {#snippet child({ props })}
        <Button
          {...props}
          variant="ghost"
          size="icon-sm"
          class={onStash || onCreateTag
            ? undefined
            : hasCounts
              ? "lg:hidden"
              : "md:hidden"}
          aria-label={m.s7_topbar_more_aria()}
          title={m.s7_topbar_more_aria()}
        >
          <IconDots aria-hidden="true" />
        </Button>
      {/snippet}
    </Menu.Trigger>
    <Menu.Content
      align="end"
      class="w-max max-w-(--bits-dropdown-menu-content-available-width)"
    >
      <Menu.Group class="md:hidden">
        <Menu.Item disabled={!repoAvailable || fetching} onSelect={onFetch}
          >{@render fetchIcon()}{m.s7_op_kind_fetch()}</Menu.Item
        >
        {@render updateItems()}
        <Menu.Item
          disabled={Boolean(syncDisabledReason)}
          title={syncDisabledReason}
          onSelect={onPush}
        >
          <IconArrowUp aria-hidden="true" />{pushLabel}
        </Menu.Item>
      </Menu.Group>
      {#if hasCounts}
        <Menu.Group class="lg:hidden">
          <Menu.Separator class="md:hidden" />
          {#each counts as item (item.scope)}
            {#if item.count > 0}
              <Menu.Item onSelect={() => onShowCommits?.(item.scope)}
                ><item.icon aria-hidden="true" />{item.label}
                {item.count}</Menu.Item
              >
            {/if}
          {/each}
        </Menu.Group>
      {/if}
      {#if onStash || onCreateTag}
        <Menu.Separator class="md:hidden" />
        {#if onStash}<Menu.Item onSelect={onStash}
            ><IconArchive
              aria-hidden="true"
            />{m.s7_uncommitted_stash_btn()}</Menu.Item
          >{/if}
        {#if onCreateTag}<Menu.Item onSelect={onCreateTag}
            ><IconTag
              aria-hidden="true"
            />{m.s6_create_tag_ellipsis()}</Menu.Item
          >{/if}
      {/if}
    </Menu.Content>
  </Menu.Root>
</div>
