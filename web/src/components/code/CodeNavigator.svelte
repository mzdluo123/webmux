<script lang="ts">
  import { untrack } from "svelte";
  import type { z } from "zod";
  import { m } from "$lib/paraglide/messages.js";
  import HostDirectoryNavigator from "./HostDirectoryNavigator.svelte";
  import type { CodeContext } from "../../domains/code/code-workspace";
  import CodeExplorerToolbar from "./CodeExplorerToolbar.svelte";
  import CodeFileTree from "./CodeFileTree.svelte";
  import CodeFileActions, { type FileTarget } from "./CodeFileActions.svelte";
  import { attachFileDrop } from "../../hooks/shared/file-drop";
  import { captureDroppedSource } from "../../platform/upload-entries";
  import { longPress } from "../../hooks/shared/long-press";
  import CodeChangesList from "./CodeChangesList.svelte";
  import {
    CodeChangesSchema,
    CodeContextSchema,
    type CodeChange,
    type CodeListing,
    type CodeNavigatorState,
    type ReportedCwd,
  } from "../../contracts/schemas";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import { Label } from "$lib/components/ui/label";
  import { ListButton } from "$lib/components/ui/list-button";
  import * as NativeSelect from "$lib/components/ui/native-select";
  import * as Tabs from "$lib/components/ui/tabs";
  import IconPhoto from "~icons/tabler/photo";

  let {
    id,
    context,
    listing,
    rootListing,
    fetchDirectory,
    treeRefresh,
    activePath,
    changes,
    changesError,
    pending,
    changesEnabled,
    nav = $bindable("files"),
    query = $bindable(""),
    directory = $bindable(""),
    includeIgnored = $bindable(false),
    changeGroup = $bindable(""),
    changeQuery = $bindable(""),
    changeSearch = $bindable(""),
    load,
    openFile,
    openRight,
    openExternal,
    openDiff,
    locate,
    sessionCwd,
    reportedCwd,
    navStatus,
    root,
    rootError,
    switchRoot,
    retryRoot,
    reload,
    changed,
    restore,
    dropHost,
    dropStatus = $bindable(""),
  }: {
    id: string;
    context: z.infer<typeof CodeContextSchema> | undefined;
    listing: CodeListing | undefined;
    rootListing: CodeListing | undefined;
    fetchDirectory: (
      path: string,
      cursor: string,
      signal: AbortSignal,
    ) => Promise<CodeListing>;
    treeRefresh: number;
    activePath: string;
    changes: z.infer<typeof CodeChangesSchema> | undefined;
    changesError: string;
    pending: boolean;
    changesEnabled: boolean;
    nav: string;
    query: string;
    directory: string;
    includeIgnored: boolean;
    changeGroup: string;
    changeQuery: string;
    changeSearch: string;
    load: (append?: boolean) => void | Promise<void>;
    openFile: (path: string, nodeId: string) => void;
    openExternal?: (
      origin: CodeContext,
      path: string,
      id: string,
    ) => Promise<string>;
    openRight?: (path: string, nodeId: string, origin?: CodeContext) => void;
    openDiff: (change: CodeChange) => void;
    locate: (input: string) => Promise<void>;
    sessionCwd: string;
    reportedCwd: ReportedCwd | null;
    navStatus: string;
    root: "workspace" | "artifacts";
    /** Why the artifacts folder or its context could not be read. */
    rootError: string;
    switchRoot: (root: "workspace" | "artifacts") => void;
    retryRoot: () => void;
    reload: () => void;
    /** After a file operation; removed lists paths that no longer exist. */
    changed: (removed: string[]) => void;
    /** Reading state captured from another instance, applied once. */
    restore?: CodeNavigatorState;
    /** The code workspace; files dropped anywhere on it are uploaded. */
    dropHost?: HTMLElement;
    /** The drag hint, or the outcome of the last drop; empty when none. */
    dropStatus?: string;
  } = $props();
  let actions = $state<CodeFileActions>();
  const restored = untrack(() => restore);
  // Listings belong to the context they were captured in; a tree remounted
  // for another root starts afresh.
  const restoredContext = untrack(() => context?.contextId);
  let treeRestore = $state.raw(restored);
  let changesRestore = $state.raw(restored?.changesTop);
  let changesTop = restored?.changesTop ?? 0;
  let tree = $state<CodeFileTree>();
  let changesList = $state<CodeChangesList>();
  $effect(() => {
    if (tree && context) treeRestore = undefined;
  });
  $effect(() => {
    if (changesList) changesRestore = undefined;
  });

  /** The navigator's own reading state; the rest is the parent's. */
  export function capture(): CodeNavigatorState {
    if (changesList) changesTop = changesList.capture();
    return {
      ...(tree?.capture() ??
        treeRestore ?? { rootOpen: true, expanded: [], branches: [] }),
      changesTop,
      clipboard: actions ? actions.capture() : restored?.clipboard,
    };
  }

  // Files dragged from the system onto the workspace upload into the folder
  // row under the pointer, or the root anywhere else.
  let drag = $state<{ target: FileTarget; refusal: string }>();
  const dragHint = (target: FileTarget, refusal: string) =>
    refusal || m.s5_drop_to_upload({ target: target.path || target.name });
  function dropTarget(event: DragEvent): FileTarget {
    const element = event.target instanceof Element ? event.target : null;
    return (
      tree?.dropTarget(element) ?? {
        nodeId: "",
        path: "",
        name: m.s5_root_directory(),
        kind: "directory",
      }
    );
  }
  function hover(transfer: DataTransfer, event: DragEvent) {
    const target = dropTarget(event);
    const refusal = actions?.uploadRefusal() ?? "";
    transfer.dropEffect = refusal ? "none" : "copy";
    if (drag?.target.nodeId !== target.nodeId || drag.refusal !== refusal) {
      drag = { target, refusal };
      dropStatus = dragHint(target, refusal);
    }
  }
  async function receive(transfer: DataTransfer, into: FileTarget) {
    // Entries can only be read while the drop event is dispatched.
    const source = captureDroppedSource(transfer);
    if (!actions) return;
    const refusal = actions.uploadRefusal();
    if (refusal) {
      actions.refuse(refusal);
      dropStatus = refusal;
      return;
    }
    dropStatus = "";
    dropStatus = await actions.uploadSource(source, into);
  }
  $effect(() => {
    const host = dropHost;
    if (!host || hostActive) return;
    const detachDrop = attachFileDrop(host, {
      exclusive: true,
      requireFileOnLeave: true,
      onEnter: hover,
      onOver: hover,
      onLeave: () => {
        drag = undefined;
        dropStatus = "";
      },
      onDrop: (transfer, event) => {
        drag = undefined;
        void receive(transfer, dropTarget(event));
      },
    });
    return () => {
      detachDrop();
      drag = undefined;
    };
  });
  let hostActive = $state(false);
  export function leaveHostDirectory() {
    hostActive = false;
  }
  let collapse = $state(0);
</script>

<nav
  class="code-navigation flex min-h-0 shrink-0 flex-col overflow-hidden border-r bg-rail"
  aria-label={m.s5_files_and_changes_nav()}
>
  <Tabs.Root
    class="min-h-0 flex-1"
    value={hostActive ? "filesystem" : root}
    activationMode="manual"
    onValueChange={(value) => {
      hostActive = value === "filesystem";
      if (value === "artifacts" || value === "workspace") switchRoot(value);
    }}
  >
    <div class="shrink-0 border-b">
      <Tabs.List
        variant="line"
        class="w-full justify-start overflow-x-auto"
        aria-label={m.s5_code_root()}
      >
        <Tabs.Trigger value="workspace" class="flex-none"
          >{m.s5_workspace()}</Tabs.Trigger
        >
        <Tabs.Trigger value="artifacts" class="flex-none"
          >{m.s5_artifacts_folder()}</Tabs.Trigger
        >
        <Tabs.Trigger value="filesystem" class="flex-none"
          >{m.host_dir_tab()}</Tabs.Trigger
        >
      </Tabs.List>
    </div>
    {#each ["workspace", "artifacts"] as value (value)}
      <Tabs.Content {value} class="flex min-h-0 flex-col">
        {#if !hostActive && value === root}
          {@render codeRoot()}
        {/if}
      </Tabs.Content>
    {/each}
    <Tabs.Content value="filesystem" class="flex min-h-0 flex-col">
      {#if hostActive}
        {#key id}
          <HostDirectoryNavigator {id} {openExternal} {openRight} {changed} />
        {/key}
      {/if}
    </Tabs.Content>
  </Tabs.Root>
</nav>

{#snippet codeRoot()}
  {#if rootError}<div class="flex shrink-0 items-center gap-1 px-2 pt-1">
      <p role="alert" class="min-w-0 flex-1 text-xs break-all text-destructive">
        {m.s5_artifacts_unavailable({ error: rootError })}
      </p>
      <Button variant="outline" size="sm" onclick={retryRoot}
        >{m.s5_retry()}</Button
      >
    </div>
  {/if}
  {#if context?.rootPath}<p
      class="shrink-0 truncate px-2 text-xs text-muted-foreground"
      title={context.rootPath}
    >
      {context.rootPath}
    </p>{/if}
  {#if navStatus}<div class="flex shrink-0 items-center gap-1 px-2 pt-1">
      <p
        role="status"
        class="min-w-0 flex-1 truncate text-xs text-warning"
        title={navStatus}
      >
        {navStatus}
      </p>
      <Button variant="outline" size="sm" onclick={reload}
        >{m.s5_refresh_nav()}</Button
      >
    </div>
  {/if}
  <Tabs.Root
    class="min-h-0 flex-1"
    value={nav}
    onValueChange={(v) => {
      nav = v;
      if (v === "changes" || query || !rootListing) void load();
    }}
  >
    <Tabs.List variant="line" class="w-full justify-start"
      ><Tabs.Trigger value="files" class="flex-none"
        >{m.s5_files_tab()}</Tabs.Trigger
      >{#if root !== "artifacts"}<Tabs.Trigger value="changes" class="flex-none"
          >{m.s5_changes_tab()}</Tabs.Trigger
        >{/if}</Tabs.List
    >
    <Tabs.Content value="files" class="flex min-h-0 flex-col">
      <CodeExplorerToolbar
        {context}
        {pending}
        {root}
        {sessionCwd}
        {reportedCwd}
        bind:query
        bind:directory
        bind:includeIgnored
        bind:collapse
        {load}
        {reload}
        {locate}
      />
      <CodeFileActions
        bind:this={actions}
        {id}
        {context}
        {includeIgnored}
        {openFile}
        {openRight}
        {changed}
        restore={restored?.clipboard}
      />
      {#if drag}<p
          role="status"
          class={[
            "shrink-0 px-2 py-1 text-xs break-all",
            drag.refusal ? "text-destructive" : "text-muted-foreground",
          ]}
        >
          {dragHint(drag.target, drag.refusal)}
        </p>{/if}
      <div class:hidden={!!query} class="flex min-h-0 flex-1 flex-col">
        {#key context?.contextId}
          <CodeFileTree
            bind:this={tree}
            restore={context?.contextId === restoredContext
              ? treeRestore
              : undefined}
            dropPath={drag && !drag.refusal ? drag.target.path : null}
            listing={rootListing}
            rootPath={context?.rootPath ?? ""}
            {pending}
            {activePath}
            {directory}
            refresh={treeRefresh}
            {collapse}
            {fetchDirectory}
            {openFile}
            loadMore={() => load(true)}
            menu={(node, at, row) => actions?.show(node, at, row)}
          />
        {/key}
      </div>
      {#if query}
        <div class="min-h-0 flex-1 overflow-auto p-1">
          {#each listing?.children ?? [] as node (node.nodeId)}
            <ListButton
              variant="row"
              class="block w-full"
              title={node.path}
              disabled={node.kind === "inaccessible" ||
                node.kind === "special" ||
                node.kind === "boundary" ||
                node.kind === "symlink"}
              onclick={() => {
                if (node.kind === "directory") {
                  directory = node.path;
                  query = "";
                  void load();
                } else openFile(node.path, node.nodeId);
              }}
              oncontextmenu={(event) => {
                event.preventDefault();
                if (
                  event instanceof PointerEvent &&
                  event.pointerType === "touch"
                )
                  return;
                actions?.show(
                  node,
                  { x: event.clientX, y: event.clientY },
                  event.currentTarget,
                );
              }}
              {@attach longPress((row) => actions?.show(node, row, row))}
            >
              {#if node.mediaType.startsWith("image/")}<IconPhoto
                  class="mr-1 inline size-3.5 align-[-0.125em] text-muted-foreground"
                  aria-hidden="true"
                />{/if}<span class="break-all"
                >{node.kind === "directory"
                  ? "▸ "
                  : node.kind === "inaccessible"
                    ? `${m.s5_node_inaccessible()} · `
                    : node.kind === "boundary"
                      ? `${m.s5_node_boundary()} `
                      : ""}{query ? node.path : node.name}</span
              >
              {node.gitStatus}{node.ignored
                ? ` · ${m.s5_ignored_badge()}`
                : ""}{node.linkTarget ? ` → ${node.linkTarget}` : ""}
            </ListButton>
          {/each}
          {#if listing?.nextCursor}<Button
              size="sm"
              variant="outline"
              onclick={() => load(true)}>{m.s5_next_page()}</Button
            >{/if}
          {#if listing?.limited || listing?.complete === false}<p
              role="status"
              class="p-2 text-xs"
            >
              {m.s5_results_limited_narrow_path()}
            </p>{/if}
          {#if listing?.children.length === 0 && !pending}<p
              class="p-2 text-xs"
            >
              {m.s5_no_matches_found()}
            </p>{/if}
        </div>
      {/if}
    </Tabs.Content>
    {#if root !== "artifacts"}
      <Tabs.Content value="changes" class="flex min-h-0 flex-col">
        {#if nav === "changes"}
          {#if !context?.diffAvailable}<p class="p-2 text-xs">
              {m.s5_git_diff_unavailable()}
            </p>
          {:else}
            <Label size="sm" class="mx-2 mt-2"
              >{m.s5_change_source_label()}
              <NativeSelect.Root
                size="sm"
                aria-label={m.s5_change_source_aria()}
                class="min-w-0 flex-1"
                bind:value={changeGroup}
                onchange={() => void load()}
              >
                <NativeSelect.Option value=""
                  >{m.s5_all_sources()}</NativeSelect.Option
                ><NativeSelect.Option value="unstaged"
                  >{m.s5_unstaged()}</NativeSelect.Option
                ><NativeSelect.Option value="staged"
                  >{m.s5_staged()}</NativeSelect.Option
                ><NativeSelect.Option value="untracked"
                  >{m.s5_untracked()}</NativeSelect.Option
                >
              </NativeSelect.Root>
            </Label>
            <form
              class="flex gap-1 p-2"
              onsubmit={(e) => {
                e.preventDefault();
                changeQuery = changeSearch;
                void load();
              }}
            >
              <Input
                size="sm"
                aria-label={m.s5_filter_changed_paths()}
                class="flex-1"
                bind:value={changeSearch}
                placeholder={m.s5_filter_changed_paths()}
              />
              <Button type="submit" variant="outline" size="sm"
                >{m.s5_filter_changes_btn()}</Button
              >
            </form>
            {#if changesError}<Button
                variant="outline"
                size="sm"
                onclick={() => load()}>{m.s5_refresh_changes_list()}</Button
              >{/if}
            <CodeChangesList
              bind:this={changesList}
              restore={changesRestore}
              entries={changes?.entries ?? []}
              reviewScope={context?.rootPath}
              total={changes?.total ?? 0}
              nextCursor={changes?.nextCursor ?? ""}
              version={`${changes?.contentVersion ?? ""}:${changeQuery}:${changeGroup}`}
              group={changeGroup}
              {pending}
              enabled={changesEnabled}
              onmore={() => load(true)}
              onopen={openDiff}
            />
          {/if}
        {/if}
      </Tabs.Content>
    {/if}
  </Tabs.Root>
{/snippet}
