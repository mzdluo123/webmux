<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import { errorMessage } from "../../platform/error";
  import { tick } from "svelte";
  import IconFolder from "~icons/tabler/folder";
  import IconArrowUp from "~icons/tabler/arrow-up";
  import IconHome from "~icons/tabler/home";
  import { api, hostApi } from "../../platform/api";
  import { DirectoriesSchema } from "../../contracts/schemas";
  import {
    currentDirectoryOf,
    directoryLeafName,
    ensureDirectoryPrefix,
    isRootDirectory,
    lastPathSeparator,
    parentDirectoryPath,
    trimDirectoryPath,
  } from "../../domains/workspace/directory-path";
  import { Button } from "$lib/components/ui/button";
  import * as Popover from "$lib/components/ui/popover";
  import * as Command from "$lib/components/ui/command";
  import { ScrollArea } from "$lib/components/ui/scroll-area";

  let {
    value = $bindable(""),
    endpoint = "/fs/dirs",
    baseUrl = undefined,
  }: { value: string; endpoint?: string; baseUrl?: string | null } = $props();
  let open = $state(false);
  // Prepare the floating content only when browsing is first requested, then
  // retain it through closes so the primitive can restore focus and animate.
  let browsed = $state(false);
  let query = $state("");
  let selected = $state("");
  let input = $state<HTMLInputElement | null>(null);
  let directories = $state<string[]>([]);
  let loading = $state(false);
  let error = $state("");
  let showHidden = $state(false);
  const current = $derived(currentDirectoryOf(query));
  const atRoot = $derived(isRootDirectory(current));
  const queryLeaf = $derived(query.slice(lastPathSeparator(query) + 1));
  const visible = $derived(
    directories.filter(
      (dir) =>
        showHidden ||
        queryLeaf.startsWith(".") ||
        !directoryLeafName(dir).startsWith("."),
    ),
  );

  function startBrowse(nextOpen: boolean) {
    if (nextOpen) {
      browsed = true;
      query = ensureDirectoryPrefix(value || "~");
      selected = "";
    }
  }

  async function enter(dir: string) {
    query = ensureDirectoryPrefix(dir);
    selected = "";
    await tick();
    input?.focus();
  }

  function parent() {
    const trimmed = trimDirectoryPath(current);
    const next = trimmed === "~" ? "/" : parentDirectoryPath(trimmed) || "/";
    void enter(next);
  }

  function choose() {
    value = trimDirectoryPath(current) || "/";
    open = false;
  }

  $effect(() => {
    if (!open) return;
    const prefix = query;
    const targetBaseUrl = baseUrl;
    let active = true;
    directories = [];
    selected = "";
    loading = true;
    error = "";
    const timer = setTimeout(() => {
      const requestPath = endpoint + "?prefix=" + encodeURIComponent(prefix);
      const pending =
        targetBaseUrl !== undefined
          ? hostApi(
              targetBaseUrl,
              requestPath,
              DirectoriesSchema,
              "GET",
              undefined,
              undefined,
              {
                ignoreAuthEvent: true,
              },
            )
          : api(requestPath, DirectoriesSchema);
      void pending
        .then((result) => {
          if (active) directories = result;
        })
        .catch((err) => {
          if (active) error = errorMessage(err);
        })
        .finally(() => {
          if (active) loading = false;
        });
    }, 150);
    return () => {
      active = false;
      clearTimeout(timer);
    };
  });
</script>

<Popover.Root bind:open onOpenChange={startBrowse}>
  <Popover.Trigger>
    {#snippet child({ props })}
      <Button {...props} variant="outline" aria-label={m.s8_dir_browse_aria()}
        >{m.s8_dir_browse()}</Button
      >
    {/snippet}
  </Popover.Trigger>
  {#if browsed}<Popover.Content
      data-directory-picker
      class="w-[min(90vw,520px)] gap-0 overflow-hidden p-0"
      align="end"
      onOpenAutoFocus={(event) => {
        event.preventDefault();
        input?.focus();
      }}
    >
      <Command.Root class="contents" shouldFilter={false} bind:value={selected}>
        <div class="flex shrink-0 items-center gap-1 border-b px-2 py-2">
          <Button
            type="button"
            variant="ghost"
            size="icon"
            aria-label={m.s8_dir_parent_aria()}
            title={m.s8_dir_parent_title()}
            disabled={atRoot}
            onclick={parent}
            ><IconArrowUp class="size-4" aria-hidden="true" /></Button
          >
          <Button
            type="button"
            variant="ghost"
            size="icon"
            aria-label={m.s8_dir_home()}
            title={m.s8_dir_home()}
            onclick={() => enter("~")}
            ><IconHome class="size-4" aria-hidden="true" /></Button
          >
          <span
            class="min-w-0 flex-1 truncate font-mono text-xs"
            title={current}>{current}</span
          >
          <Button
            type="button"
            variant="ghost"
            size="sm"
            aria-pressed={showHidden}
            onclick={() => (showHidden = !showHidden)}
            >{showHidden
              ? m.s8_dir_hide_dotfiles()
              : m.s8_dir_show_hidden()}</Button
          >
        </div>
        <Command.Input
          bind:value={query}
          bind:ref={input}
          placeholder={m.s8_dir_input_placeholder()}
          aria-label={m.s8_dir_input_aria()}
          autocapitalize="off"
          autocorrect="off"
          spellcheck={false}
          onkeydown={(event) => {
            if (event.altKey && event.key === "ArrowUp") {
              event.preventDefault();
              event.stopPropagation();
              parent();
            } else if (event.key === "Tab" && !event.shiftKey && selected) {
              event.preventDefault();
              void enter(selected);
            }
          }}
        />
        <ScrollArea
          type="always"
          data-directory-scroll
          class="m-2 min-h-0 flex-1 overflow-hidden"
          scrollbarYClasses="bg-muted/50 [&_[data-slot=scroll-area-thumb]]:bg-muted-foreground"
        >
          <Command.List class="max-h-none overflow-visible pr-3">
            <Command.Empty>
              {loading
                ? m.s8_dir_loading()
                : error
                  ? m.s8_dir_failed()
                  : m.s8_dir_empty()}
            </Command.Empty>
            {#each visible as dir (dir)}
              <Command.Item value={dir} onSelect={() => enter(dir)}>
                <IconFolder
                  class="size-4 text-muted-foreground"
                  aria-hidden="true"
                />
                <span class="min-w-0 flex-1 truncate" title={dir}
                  >{directoryLeafName(dir)}</span
                >
                <span class="text-muted-foreground" aria-hidden="true">›</span>
              </Command.Item>
            {/each}
          </Command.List>
        </ScrollArea>
      </Command.Root>
      {#if error}<p role="alert" class="px-3 py-2 text-xs text-destructive">
          {error}
        </p>{/if}
      <div
        class="flex shrink-0 items-center justify-between gap-2 border-t p-2"
      >
        <span class="text-xs text-muted-foreground">{m.s8_dir_kbd_hint()}</span>
        <Button
          type="button"
          size="sm"
          disabled={loading || !!error}
          onclick={choose}>{m.s8_dir_choose_current()}</Button
        >
      </div>
    </Popover.Content>{/if}
</Popover.Root>

<style>
  :global([data-directory-picker]) {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: auto auto minmax(0, 1fr) auto;
    max-height: min(
      calc(100dvh - 1rem),
      calc(
        var(--bits-popover-content-available-height, calc(100dvh - 1rem)) - 1px
      )
    );
  }

  :global([data-directory-scroll] [data-slot="scroll-area-viewport"]) {
    max-height: min(45dvh, 320px);
  }
</style>
