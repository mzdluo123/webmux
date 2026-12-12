<script lang="ts">
  import IconFilter from "~icons/tabler/filter";
  import IconFilterFilled from "~icons/tabler/filter-filled";
  import IconGitBranch from "~icons/tabler/git-branch";
  import IconRefresh from "~icons/tabler/refresh";
  import IconRestore from "~icons/tabler/restore";
  import IconSearch from "~icons/tabler/search";
  import IconX from "~icons/tabler/x";
  import { Button } from "$lib/components/ui/button";
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import { Input } from "$lib/components/ui/input";
  import * as InputGroup from "$lib/components/ui/input-group";
  import { Label } from "$lib/components/ui/label";
  import * as Popover from "$lib/components/ui/popover";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import {
    SegmentedControl,
    SegmentedControlItem,
  } from "$lib/components/ui/segmented-control";
  import { m } from "$lib/paraglide/messages.js";
  import type {
    GitLogFilterCallbacks,
    GitLogFilterFields,
  } from "./git-log-pane-types";

  let {
    scope,
    branchFilter,
    searchQuery,
    authorFilter = "",
    sinceFilter = "",
    untilFilter = "",
    pathFilter,
    refsChanged = false,
    selectionNotice = null,
    compareBaseMarkOid = null,
    refDrawerOpen = false,
    onOpenRefDrawer,
    onResetLayout,
    onRefreshHistory,
    onScopeChange,
    onSearchChange,
    onAuthorChange,
    onSinceChange,
    onUntilChange,
    onPathFilterChange,
    onClearBranchFilter,
    onClearFilters,
    onJumpToHead,
    onDismissSelectionNotice,
    onCancelCompareMark,
  }: GitLogFilterFields &
    GitLogFilterCallbacks & {
      refDrawerOpen?: boolean;
      onOpenRefDrawer?: () => void;
      onResetLayout?: () => void;
      onClearBranchFilter: () => void;
      onCancelCompareMark?: () => void;
    } = $props();

  const id = $props.id();
  let filtersOpen = $state(false);
  let filterButton = $state<HTMLButtonElement | null>(null);
  const hasPopoverFilter = $derived(
    scope !== "all" ||
      Boolean(
        authorFilter.trim() ||
        sinceFilter.trim() ||
        untilFilter.trim() ||
        pathFilter.trim(),
      ),
  );
  const hasAnyActiveFilter = $derived(
    hasPopoverFilter || branchFilter !== null || Boolean(searchQuery.trim()),
  );
</script>

<div class="space-y-2 border-b bg-background px-2.5 py-1.5">
  <div class="flex min-w-0 items-center gap-1">
    {#if onOpenRefDrawer}
      <Button
        size="icon-sm"
        variant="ghost"
        aria-label={m.s6_filter_open_ref_drawer_aria()}
        title={m.s6_filter_open_ref_drawer_aria()}
        aria-haspopup="dialog"
        aria-expanded={refDrawerOpen}
        onclick={onOpenRefDrawer}
      >
        <IconGitBranch aria-hidden="true" />
      </Button>
    {/if}

    <InputGroup.Root
      class="h-(--control-sm) flex-1 max-sm:h-(--control-touch-compact) any-pointer-coarse:h-(--control-touch-compact)"
    >
      <InputGroup.Addon><IconSearch aria-hidden="true" /></InputGroup.Addon>
      <InputGroup.Input
        value={searchQuery}
        placeholder={m.s6_filter_search_placeholder()}
        aria-label={m.s6_filter_search_aria()}
        oninput={(e) => onSearchChange(e.currentTarget.value)}
      />
    </InputGroup.Root>

    {#if branchFilter !== null}
      {@const clearLabel = m.s6_filter_clear_branch({ ref: branchFilter })}
      <Button
        size="sm"
        variant="outline"
        class="min-w-0 max-w-1/3"
        aria-label={clearLabel}
        title={clearLabel}
        onclick={() => {
          onClearBranchFilter();
          filterButton?.focus({ preventScroll: true });
        }}
      >
        <span class="min-w-0 truncate">{branchFilter}</span>
        <IconX aria-hidden="true" data-icon="inline-end" />
      </Button>
    {/if}

    <Popover.Root bind:open={filtersOpen}>
      <Popover.Trigger>
        {#snippet child({ props })}
          <Button
            {...props}
            bind:ref={filterButton}
            size="icon-sm"
            variant="ghost"
            aria-label={m.s6_filter_controls()}
            aria-describedby={hasPopoverFilter ? `${id}-active` : undefined}
            title={m.s6_filter_controls()}
          >
            {#if hasPopoverFilter}
              <IconFilterFilled aria-hidden="true" />
              <span class="sr-only" id={`${id}-active`}
                >{m.s6_filter_active_plain()}</span
              >
            {:else}
              <IconFilter aria-hidden="true" />
            {/if}
          </Button>
        {/snippet}
      </Popover.Trigger>
      <Popover.Content
        align="end"
        role="dialog"
        aria-label={m.s6_filter_controls()}
        class="max-h-(--bits-popover-content-available-height) w-80 max-w-[calc(100vw-1rem)] overflow-hidden p-0"
      >
        <ScrollArea
          viewportClasses="max-h-(--bits-popover-content-available-height)"
        >
          <div class="flex min-w-0 flex-col gap-2.5 p-3">
            <Popover.Title>
              {m.s6_filter_controls()}
            </Popover.Title>
            <SegmentedControl
              size="form"
              wrap
              value={scope}
              onValueChange={(val) => {
                if (
                  val === "all" ||
                  val === "branch" ||
                  val === "task" ||
                  val === "to-push" ||
                  val === "incoming"
                ) {
                  onScopeChange(val);
                }
              }}
              aria-label={m.s6_filter_scope_aria()}
            >
              <SegmentedControlItem value="all">
                {m.s6_filter_scope_all()}
              </SegmentedControlItem>
              <SegmentedControlItem value="branch">
                {m.s6_log_tree_current_branch()}
              </SegmentedControlItem>
              <SegmentedControlItem value="task">
                {m.s6_filter_scope_task()}
              </SegmentedControlItem>
              <SegmentedControlItem value="to-push">
                {m.s6_filter_scope_to_push()}
              </SegmentedControlItem>
              <SegmentedControlItem value="incoming">
                {m.s6_filter_scope_incoming()}
              </SegmentedControlItem>
            </SegmentedControl>

            <div class="grid min-w-0 gap-1.5">
              <Label for={`${id}-path`}>{m.s6_filter_path_aria()}</Label>
              <Input
                id={`${id}-path`}
                mono
                value={pathFilter}
                placeholder={m.s6_filter_path_placeholder()}
                oninput={(e) => onPathFilterChange(e.currentTarget.value)}
              />
            </div>
            <div class="grid min-w-0 gap-1.5">
              <Label for={`${id}-author`}>{m.s6_filter_author_aria()}</Label>
              <Input
                id={`${id}-author`}
                value={authorFilter}
                placeholder={m.s6_filter_author_placeholder()}
                oninput={(e) => onAuthorChange?.(e.currentTarget.value)}
              />
            </div>
            <div class="grid min-w-0 gap-1.5">
              <Label for={`${id}-since`}>{m.s6_filter_since_aria()}</Label>
              <Input
                id={`${id}-since`}
                type="date"
                value={sinceFilter}
                title={m.s6_filter_since_tooltip()}
                oninput={(e) => onSinceChange?.(e.currentTarget.value)}
              />
            </div>
            <div class="grid min-w-0 gap-1.5">
              <Label for={`${id}-until`}>{m.s6_filter_until_aria()}</Label>
              <Input
                id={`${id}-until`}
                type="date"
                value={untilFilter}
                title={m.s6_filter_until_tooltip()}
                oninput={(e) => onUntilChange?.(e.currentTarget.value)}
              />
            </div>

            {#if (hasAnyActiveFilter && onClearFilters) || onRefreshHistory || onResetLayout}
              <div class="flex flex-wrap gap-1.5 border-t pt-2">
                {#if hasAnyActiveFilter && onClearFilters}
                  <Button
                    size="sm"
                    variant="outline"
                    wrap
                    onclick={() => {
                      filtersOpen = false;
                      onClearFilters?.();
                    }}
                  >
                    <IconX aria-hidden="true" />
                    {m.s6_filter_reset_all()}
                  </Button>
                {/if}
                {#if onRefreshHistory}
                  <Button
                    size="sm"
                    variant="outline"
                    wrap
                    onclick={() => {
                      filtersOpen = false;
                      onRefreshHistory?.();
                    }}
                  >
                    <IconRefresh aria-hidden="true" />
                    {m.s6_filter_refresh_history()}
                  </Button>
                {/if}
                {#if onResetLayout}
                  <Button
                    size="sm"
                    variant="outline"
                    wrap
                    onclick={() => {
                      filtersOpen = false;
                      onResetLayout?.();
                    }}
                  >
                    <IconRestore aria-hidden="true" />
                    {m.s6_filter_reset_layout()}
                  </Button>
                {/if}
              </div>
            {/if}
          </div>
        </ScrollArea>
      </Popover.Content>
    </Popover.Root>
  </div>

  {#if refsChanged && onRefreshHistory}
    <InlineNotice tone="info">
      {m.s6_filter_refs_changed_notice()}
      {#snippet actions()}
        <Button size="sm" variant="outline" onclick={onRefreshHistory}>
          {m.s6_filter_refresh_btn()}
        </Button>
      {/snippet}
    </InlineNotice>
  {/if}

  {#if selectionNotice}
    <InlineNotice tone="warning">
      {selectionNotice.message}
      {#snippet actions()}
        {#if selectionNotice.canJumpHead && onJumpToHead}
          <Button size="sm" variant="outline" onclick={onJumpToHead}>
            {m.s6_filter_jump_to_head()}
          </Button>
        {/if}
        {#if onDismissSelectionNotice}
          <Button size="sm" variant="ghost" onclick={onDismissSelectionNotice}>
            {m.s6_close()}
          </Button>
        {/if}
      {/snippet}
    </InlineNotice>
  {/if}

  {#if compareBaseMarkOid}
    <InlineNotice tone="info">
      {m.s6_filter_compare_mark_before()}<code class="font-mono"
        >{compareBaseMarkOid.slice(0, 7)}</code
      >{m.s6_filter_compare_mark_after()}
      {#snippet actions()}
        {#if onCancelCompareMark}
          <Button size="sm" variant="ghost" onclick={onCancelCompareMark}>
            {m.s6_cancel()}
          </Button>
        {/if}
      {/snippet}
    </InlineNotice>
  {/if}
</div>
