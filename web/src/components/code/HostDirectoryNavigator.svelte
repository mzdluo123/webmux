<script lang="ts">
  import { onDestroy } from "svelte";
  import { m } from "$lib/paraglide/messages.js";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import { ListButton } from "$lib/components/ui/list-button";
  import IconFolder from "~icons/tabler/folder";
  import IconFile from "~icons/tabler/file";
  import { api, APIError } from "../../platform/api";
  import { errorMessage } from "../../platform/error";
  import {
    CodeContextSchema,
    CodeLocationSchema,
    CodeListingSchema,
    type CodeListing,
  } from "../../contracts/schemas";
  import type { CodeContext } from "../../domains/code/code-workspace";

  let {
    id,
    active = $bindable(false),
    openExternal,
  }: {
    id: string;
    active: boolean;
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
  let address = $state("");
  let error = $state("");
  let busy = $state(false);
  let request: AbortController | undefined;
  onDestroy(() => request?.abort());

  export function reset() {
    request?.abort();
    active = false;
    current = undefined;
    address = "";
    error = "";
    busy = false;
  }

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
      active = true;
    } catch (cause) {
      if (!controller.signal.aborted) error = errorMessage(cause);
    } finally {
      if (!controller.signal.aborted) busy = false;
    }
  }
</script>

<div class="flex flex-wrap gap-1 px-2 pt-1">
  <Button
    variant="outline"
    size="sm"
    onclick={() => navigate({ location: "home" })}>{m.host_dir_home()}</Button
  >
  <Button
    variant="outline"
    size="sm"
    onclick={() => navigate({ location: "temp" })}>{m.host_dir_temp()}</Button
  >
</div>
<form
  class="flex gap-1 p-2"
  onsubmit={(event) => {
    event.preventDefault();
    void navigate({ absolutePath: address });
  }}
>
  <Input
    size="sm"
    class="min-w-0 flex-1"
    aria-label={m.host_dir_address()}
    placeholder={m.host_dir_address()}
    bind:value={address}
  />
  <Button type="submit" size="sm" variant="outline">{m.host_dir_open()}</Button>
</form>
{#if error}<p role="alert" class="px-2 text-xs text-destructive">
    {error}
  </p>{/if}
{#if busy}<p role="status" class="px-2 text-xs">{m.s5_reading_dir()}</p>{/if}
{#if active && current}
  <div class="flex items-center gap-1 px-2">
    <Button
      size="sm"
      variant="outline"
      disabled={!current.path}
      onclick={() =>
        navigate({
          absolutePath: "/" + current!.path.split("/").slice(0, -1).join("/"),
        })}>{m.host_dir_parent()}</Button
    >
    <span class="min-w-0 overflow-x-auto text-xs">/{current.path}</span>
  </div>
  <div class="min-h-0 overflow-auto p-2">
    {#each current.listing.children as child (child.nodeId)}
      <ListButton
        variant="file-tree"
        disabled={!["file", "directory", "symlink"].includes(child.kind)}
        onclick={() => {
          if (child.kind === "file")
            void openExternal?.(current!.origin, child.path, child.nodeId);
          else void navigate({ absolutePath: "/" + child.path });
        }}
      >
        {#if child.kind === "file"}<IconFile />{:else}<IconFolder />{/if}
        <span class="truncate">{child.name}</span>
      </ListButton>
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
