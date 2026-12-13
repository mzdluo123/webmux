<script lang="ts">
  import { onMount, untrack } from "svelte";
  import { m } from "$lib/paraglide/messages.js";
  import { errorMessage } from "../../platform/error";
  import { api, hostApi } from "../../platform/api";
  import {
    featureAvailable,
    featureCapabilityRevision,
    getCachedHostCapabilities,
  } from "../../platform/feature-host.svelte";
  import {
    RegisterRepositoryRequestSchema,
    RepositorySchema,
  } from "../../contracts/schemas";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import { Label } from "$lib/components/ui/label";
  import { ResponsiveDialog } from "$lib/components/ui/responsive-dialog";
  import {
    SegmentedControl,
    SegmentedControlItem,
  } from "$lib/components/ui/segmented-control";
  import { getFeatureContributions } from "../../features/context";
  import {
    parentDirectoryOf,
    suggestProjectClonePath,
  } from "../../domains/workspace/project-clone-path";
  import type { HostSidebarSource } from "../../hooks/shared/shell.svelte";
  import { createRepositoryClone } from "../../hooks/workspace/repository-clone.svelte";
  import HostTargetSelect from "../shared/HostTargetSelect.svelte";
  import RepositoryCloneForm from "./RepositoryCloneForm.svelte";

  const LocalDirectoryPicker =
    getFeatureContributions().creation.DirectoryPicker;

  type AddMode = "local" | "git";

  let {
    defaultCwd,
    hostSources,
    initialHostId,
    initialMode,
    onclose,
    onchange,
  }: {
    defaultCwd: string;
    hostSources?: readonly HostSidebarSource[];
    initialHostId?: string;
    initialMode?: AddMode;
    onclose: () => void;
    onchange: () => void;
  } = $props();

  const hosts = $derived(hostSources?.map((s) => s.host) ?? []);
  let selectedHostId = $state(
    untrack(() => initialHostId ?? hostSources?.[0]?.host.id ?? ""),
  );
  const selectedSource = $derived(
    hostSources?.find((s) => s.host.id === selectedHostId),
  );
  const targetBaseUrl = $derived(
    selectedSource && !selectedSource.isActive
      ? selectedSource.baseUrl
      : undefined,
  );
  const targetDefaultCwd = $derived(selectedSource?.setup?.cwd ?? defaultCwd);

  const clone = createRepositoryClone(() => {
    onchange();
    onclose();
  });

  const initialPending = untrack(() => clone.pending);
  const initialHasPending = untrack(
    () => initialPending !== null && initialPending.hostId === selectedHostId,
  );

  let mode = $state<AddMode>(
    untrack(() => initialMode ?? (initialHasPending ? "git" : "local")),
  );
  let path = $state("");
  let localBusy = $state(false);
  let localError = $state("");

  let cloneUrl = $state(
    untrack(() =>
      initialHasPending && initialPending ? initialPending.url : "",
    ),
  );
  let cloneParent = $state(
    untrack(() =>
      initialHasPending && initialPending
        ? parentDirectoryOf(initialPending.path) || targetDefaultCwd
        : targetDefaultCwd,
    ),
  );
  let clonePath = $state(
    untrack(() =>
      initialHasPending && initialPending ? initialPending.path : "",
    ),
  );
  let clonePathManual = $state(initialHasPending);
  let retriedRequest = $state("");

  const cloneAvailable = $derived.by(() => {
    featureCapabilityRevision();
    if (targetBaseUrl === undefined) return featureAvailable("workspace.clone");
    const cached = getCachedHostCapabilities(selectedHostId || null);
    if (!cached) return true;
    return cached.capabilities.some(
      (capability) =>
        capability.id === "workspace.clone" && capability.available,
    );
  });

  const pendingForHost = $derived(
    clone.pending && clone.pending.hostId === selectedHostId
      ? clone.pending
      : null,
  );
  const activeOperation = $derived(
    pendingForHost || !clone.pending ? clone.operation : null,
  );
  const registrationFailed = $derived(
    activeOperation?.state === "registration_failed",
  );
  const showRegistrationRetry = $derived(
    registrationFailed ||
      (!clone.error &&
        activeOperation?.state === "registering" &&
        pendingForHost?.requestId === retriedRequest),
  );
  const retryUnavailable = $derived(
    clone.submitting || (showRegistrationRetry && !registrationFailed),
  );
  const dialogBusy = $derived(localBusy || clone.submitting);
  const controlsLocked = $derived(dialogBusy || !!pendingForHost);

  onMount(() => {
    return () => {
      clone.dispose();
    };
  });

  $effect(() => {
    featureCapabilityRevision();
    const hostId = selectedHostId;
    const canClone = cloneAvailable;
    const baseUrl = targetBaseUrl;
    untrack(() => {
      if (clone.pending && clone.pending.hostId === hostId && canClone) {
        void clone.resume(hostId, { baseUrl });
      }
    });
    return () => {};
  });

  function selectHost(next: string) {
    selectedHostId = next;
    path = "";
    localError = "";
    clone.clearFeedback();
    const nextSource = hostSources?.find((s) => s.host.id === next);
    const nextCwd = nextSource?.setup?.cwd ?? defaultCwd;
    cloneParent = nextCwd;
    if (clone.pending && clone.pending.hostId === next) {
      cloneUrl = clone.pending.url;
      clonePath = clone.pending.path;
      clonePathManual = true;
      mode = "git";
    } else if (!clonePathManual) {
      clonePath = suggestProjectClonePath(nextCwd, cloneUrl);
    }
  }

  function selectMode(next: string) {
    if (next !== "local" && next !== "git") return;
    if (controlsLocked) return;
    mode = next;
    localError = "";
    clone.clearFeedback();
    if (next === "git" && !clonePathManual && !clonePath.trim() && cloneUrl) {
      clonePath = suggestProjectClonePath(
        cloneParent || targetDefaultCwd,
        cloneUrl,
      );
    }
  }

  function retryClone() {
    if (retryUnavailable || !pendingForHost) return;
    if (registrationFailed) {
      retriedRequest = pendingForHost.requestId;
      void clone.retryRegistration({ baseUrl: targetBaseUrl });
    } else if (clone.error) {
      void clone.resume(selectedHostId, { baseUrl: targetBaseUrl });
    }
  }

  async function addLocal() {
    localBusy = true;
    localError = "";
    try {
      if (targetBaseUrl !== undefined) {
        await hostApi(
          targetBaseUrl,
          "/repositories",
          RepositorySchema,
          "POST",
          { path },
          undefined,
          {
            bodySchema: RegisterRepositoryRequestSchema,
            ignoreAuthEvent: true,
          },
        );
      } else {
        await api(
          "/repositories",
          RepositorySchema,
          "POST",
          { path },
          undefined,
          RegisterRepositoryRequestSchema,
        );
      }
      onchange();
      onclose();
    } catch (err) {
      localError = errorMessage(err);
    } finally {
      localBusy = false;
    }
  }

  async function submitClone() {
    if (clone.submitting || !!pendingForHost || !cloneAvailable) return;
    const trimmedUrl = cloneUrl.trim();
    const trimmedPath = clonePath.trim();
    if (!trimmedUrl || !trimmedPath) return;
    await clone.start(trimmedUrl, trimmedPath, {
      hostId: selectedHostId,
      baseUrl: targetBaseUrl,
    });
  }
</script>

<ResponsiveDialog
  title={m.s8_add_repo_title()}
  description={mode === "local"
    ? m.s8_add_repo_desc()
    : m.s8_add_repo_clone_desc()}
  {onclose}
  busy={dialogBusy}
>
  <form
    class="space-y-4"
    onsubmit={(event) => {
      event.preventDefault();
      if (mode === "local") void addLocal();
      else void submitClone();
    }}
  >
    {#if hosts.length > 1}
      <div class="space-y-2">
        <Label>{m.host_target_label()}</Label>
        <HostTargetSelect
          {hosts}
          value={selectedHostId}
          disabled={controlsLocked}
          onchange={selectHost}
        />
      </div>
    {/if}

    <SegmentedControl
      size="form"
      wrap
      value={mode}
      onValueChange={selectMode}
      aria-label={m.s8_add_repo_mode_aria()}
      disabled={controlsLocked}
    >
      <SegmentedControlItem value="local">
        {m.s8_add_repo_mode_local()}
      </SegmentedControlItem>
      <SegmentedControlItem value="git">
        {m.s8_add_repo_mode_git()}
      </SegmentedControlItem>
    </SegmentedControl>

    {#if mode === "local"}
      <div class="space-y-2">
        <Label for="repository-path">{m.s8_add_repo_dir_label()}</Label>
        <div class="flex min-w-0 gap-2">
          <Input
            id="repository-path"
            bind:value={path}
            mono
            placeholder={targetDefaultCwd}
            disabled={localBusy}
            required
            autocomplete="off"
            autocapitalize="off"
            autocorrect="off"
            spellcheck={false}
          />
          {#if LocalDirectoryPicker}<fieldset disabled={localBusy}>
              <LocalDirectoryPicker bind:value={path} baseUrl={targetBaseUrl} />
            </fieldset>{/if}
        </div>
      </div>
      <p class="text-sm text-muted-foreground">
        {m.s8_add_repo_not_git_hint()}
      </p>
      {#if localError}<p
          role="alert"
          class="wrap-anywhere text-sm text-destructive"
        >
          {localError}
        </p>{/if}
      <div class="flex justify-end gap-2">
        <Button
          type="button"
          variant="outline"
          disabled={localBusy}
          onclick={onclose}>{m.s8_cancel()}</Button
        >
        <Button type="submit" disabled={localBusy || !path.trim()}
          >{localBusy ? m.s8_adding_ellipsis() : m.s8_add_repo_title()}</Button
        >
      </div>
    {:else}
      <RepositoryCloneForm
        defaultCwd={targetDefaultCwd}
        {targetBaseUrl}
        {cloneAvailable}
        submitting={clone.submitting}
        {dialogBusy}
        error={clone.error}
        operation={activeOperation}
        pendingPath={pendingForHost?.path ?? ""}
        tracking={!!pendingForHost}
        bind:cloneUrl
        bind:cloneParent
        bind:clonePath
        bind:clonePathManual
        {showRegistrationRetry}
        {retryUnavailable}
        onclearfeedback={() => clone.clearFeedback()}
        onretry={retryClone}
        onstoptracking={() => clone.stopTracking()}
        {onclose}
      />
    {/if}
  </form>
</ResponsiveDialog>
