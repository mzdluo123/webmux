<script lang="ts">
  import { onDestroy } from "svelte";
  import { m } from "$lib/paraglide/messages.js";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import { ListButton } from "$lib/components/ui/list-button";
  import IconFolder from "~icons/tabler/folder";
  import IconFile from "~icons/tabler/file";
  import IconHome from "~icons/tabler/home";
  import IconArrowUp from "~icons/tabler/arrow-up";
  import IconArrowRight from "~icons/tabler/arrow-right";
  import { api, APIError } from "../../platform/api";
  import { errorMessage } from "../../platform/error";
  import {
    CodeContextSchema,
    CodeLocationSchema,
    CodeListingSchema,
    type CodeListing,
  } from "../../contracts/schemas";
  import type { CodeContext } from "../../domains/code/code-workspace";
  import CodeFileActions from "./CodeFileActions.svelte";
  import CodeFileMenuButton from "./CodeFileMenuButton.svelte";
  import { fileMenuRows, type FileMenu } from "../../hooks/code/file-menu-rows";
  import { openFileTreeMenu } from "../../domains/code/file-tree-menu";
  import { navigateFileTreeKey } from "../../domains/code/file-tree-keyboard";

  let {
    id,
    openExternal,
    openRight,
    changed,
  }: {
    id: string;
    changed: (removed: string[]) => void;
    openRight?: (path: string, nodeId: string, origin: CodeContext) => void;
    openExternal?: (
      origin: CodeContext,
      path: string,
      id: string,
    ) => Promise<string>;
  } = $props();

  let current = $state.raw<{
    origin: CodeContext;
    path: string;
    nodeId: string;
    listing: CodeListing;
  }>();
  let actions = $state<CodeFileActions>();
  const menu: FileMenu = (node, at, row) => actions?.show(node, at, row);
  const { hold, register } = fileMenuRows(() => menu);

  function openDirectory(path: string) {
    void navigate({ absolutePath: "/" + path });
  }
  let address = $state("");
  let error = $state("");
  let busy = $state(false);
  let request: AbortController | undefined;
  onDestroy(() => request?.abort());

  async function navigate(target: Record<string, string>, append = false) {
    request?.abort();
    const controller = new AbortController();
    request = controller;
    busy = true;
    error = "";
    const base = `/sessions/${id}/code`;
    try {
      const origin =
        current?.origin ??
        (await api(
          base + "/context?root=filesystem",
          CodeContextSchema,
          "GET",
          undefined,
          controller.signal,
        ));
      const params = new URLSearchParams({
        contextId: origin.contextId,
        ...target,
      });
      const directory =
        append && current
          ? current
          : await api(
              base + "/directory?" + params,
              CodeLocationSchema,
              "GET",
              undefined,
              controller.signal,
            );
      const fetchPage = (cursor: string) => {
        const query = new URLSearchParams({
          contextId: origin.contextId,
          nodeId: directory.nodeId,
          cursor,
        });
        return api(
          base + "/tree?" + query,
          CodeListingSchema,
          "GET",
          undefined,
          controller.signal,
        );
      };
      let cursor = append ? (current?.listing.nextCursor ?? "") : "";
      let listing: CodeListing;
      try {
        listing = await fetchPage(cursor);
      } catch (cause) {
        if (
          controller.signal.aborted ||
          !cursor ||
          !(cause instanceof APIError && cause.status === 409)
        )
          throw cause;
        cursor = "";
        listing = await fetchPage(cursor);
      }
      if (controller.signal.aborted) return;
      if (cursor && current)
        listing.children = [...current.listing.children, ...listing.children];
      current = {
        origin,
        path: directory.path,
        nodeId: directory.nodeId,
        listing,
      };
      address = "/" + directory.path;
    } catch (cause) {
      if (!controller.signal.aborted) error = errorMessage(cause);
    } finally {
      if (!controller.signal.aborted) busy = false;
    }
  }
</script>

<div class="shrink-0 px-2 py-1">
  <div class="flex flex-wrap gap-1">
    <Button
      variant="ghost"
      size="sm"
      onclick={() => navigate({ location: "home" })}
    >
      <IconHome aria-hidden="true" />
      {m.host_dir_home()}
    </Button>
    <Button
      variant="ghost"
      size="sm"
      onclick={() => navigate({ location: "temp" })}
    >
      <IconFolder aria-hidden="true" />
      {m.host_dir_temp()}
    </Button>
  </div>
  <form
    class="mt-1 flex items-center gap-1"
    onsubmit={(event) => {
      event.preventDefault();
      void navigate({ absolutePath: address });
    }}
  >
    <Button
      size="icon-sm"
      variant="ghost"
      aria-label={m.host_dir_parent()}
      title={m.host_dir_parent()}
      disabled={!current?.path}
      onclick={() =>
        navigate({
          absolutePath: "/" + current!.path.split("/").slice(0, -1).join("/"),
        })}
    >
      <IconArrowUp aria-hidden="true" />
    </Button>
    <Input
      size="sm"
      class="min-w-0 flex-1"
      aria-label={m.host_dir_address()}
      placeholder={m.host_dir_address()}
      title={address}
      bind:value={address}
    />
    <Button
      type="submit"
      size="icon-sm"
      variant="ghost"
      aria-label={m.host_dir_open()}
      title={m.host_dir_open()}
      disabled={!address}
    >
      <IconArrowRight aria-hidden="true" />
    </Button>
  </form>
</div>
{#if error}
  <p role="alert" class="px-2 text-xs break-all text-destructive">{error}</p>
{/if}
{#if busy}
  <p role="status" class="px-2 text-xs text-muted-foreground">
    {m.s5_reading_dir()}
  </p>
{/if}
{#if current}
  {@const origin = current.origin}
  {@const openFile = (path: string, nodeId: string) =>
    void openExternal?.(origin, path, nodeId)}
  <CodeFileActions
    bind:this={actions}
    {id}
    context={origin}
    includeIgnored={false}
    {openFile}
    openRight={openRight
      ? (path, nodeId) => openRight?.(path, nodeId, origin)
      : undefined}
    openHostDirectory={openDirectory}
    {changed}
  />
  <div class="min-h-0 flex-1 overflow-auto p-1" data-file-tree {@attach hold}>
    {#each current.listing.children as child (child.nodeId)}
      <div class="group/row relative">
        <ListButton
          variant="file-tree"
          data-file-entry
          title={child.name}
          disabled={!["file", "directory", "symlink"].includes(child.kind)}
          onkeydown={navigateFileTreeKey}
          oncontextmenu={(event) => openFileTreeMenu(event, child, menu)}
          {@attach register(child)}
          onclick={() =>
            child.kind === "file"
              ? openFile(child.path, child.nodeId)
              : openDirectory(child.path)}
        >
          {#if child.kind === "file"}<IconFile
              aria-hidden="true"
            />{:else}<IconFolder aria-hidden="true" />{/if}
          <span class="truncate">{child.name}</span>
        </ListButton>
        <CodeFileMenuButton node={child} {menu} />
      </div>
    {:else}<p class="text-xs">{m.s5_empty_dir()}</p>{/each}
    {#if current.listing.nextCursor}<Button
        size="sm"
        variant="outline"
        disabled={busy}
        onclick={() => navigate({}, true)}>{m.s5_next_page()}</Button
      >{/if}
    {#if current.listing.limited}<p class="text-xs">
        {m.s5_results_limited_narrow_path()}
      </p>{/if}
  </div>
{/if}
