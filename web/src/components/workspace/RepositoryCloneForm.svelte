<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import { Button } from "$lib/components/ui/button";
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import { Input } from "$lib/components/ui/input";
  import { Label } from "$lib/components/ui/label";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import type { ProjectCloneOperation } from "../../contracts/schemas";
  import {
    parentDirectoryOf,
    rebaseClonePath,
    suggestProjectClonePath,
  } from "../../domains/workspace/project-clone-path";
  import DirectoryPicker from "./DirectoryPicker.svelte";

  let {
    defaultCwd,
    targetBaseUrl,
    cloneAvailable,
    submitting,
    dialogBusy,
    error,
    operation,
    pendingPath,
    tracking,
    cloneUrl = $bindable(""),
    cloneParent = $bindable(""),
    clonePath = $bindable(""),
    clonePathManual = $bindable(false),
    showRegistrationRetry,
    retryUnavailable,
    onclearfeedback,
    onretry,
    onstoptracking,
    onclose,
  }: {
    defaultCwd: string;
    targetBaseUrl?: string | null;
    cloneAvailable: boolean;
    submitting: boolean;
    dialogBusy: boolean;
    error: string;
    operation: ProjectCloneOperation | null;
    pendingPath: string;
    tracking: boolean;
    cloneUrl: string;
    cloneParent: string;
    clonePath: string;
    clonePathManual: boolean;
    showRegistrationRetry: boolean;
    retryUnavailable: boolean;
    onclearfeedback: () => void;
    onretry: () => void;
    onstoptracking: () => void;
    onclose: () => void;
  } = $props();

  let cloneDetails = $state<HTMLElement | null>(null);

  const cloneActive = $derived(
    operation?.state === "running" || operation?.state === "registering",
  );
  const registrationFailed = $derived(
    operation?.state === "registration_failed",
  );
  const retryInProgress = $derived(showRegistrationRetry && retryUnavailable);
  const cloneFailed = $derived(
    !!error ||
      (registrationFailed && !retryInProgress) ||
      operation?.state === "failed" ||
      operation?.state === "interrupted",
  );
  const showStatus = $derived(tracking || !!error || !!operation);
  const statusText = $derived(
    error ||
      (cloneActive || retryInProgress
        ? m.s8_add_repo_cloning_or_registering()
        : operation?.state === "succeeded"
          ? m.s8_proj_clone_succeeded()
          : operation?.error || m.s8_proj_clone_resuming()),
  );
  const locked = $derived(submitting || tracking);
  const browseBase = $derived(
    parentDirectoryOf(clonePath) || cloneParent || defaultCwd,
  );
  const statusPath = $derived(pendingPath || operation?.path || "");

  $effect(() => {
    if (statusText && cloneDetails) cloneDetails.scrollTop = 0;
    return () => {};
  });

  function updateUrl(next: string) {
    cloneUrl = next;
    onclearfeedback();
    if (!clonePathManual) {
      clonePath = suggestProjectClonePath(cloneParent || defaultCwd, next);
    }
  }

  function updatePath(next: string) {
    clonePath = next;
    clonePathManual = Boolean(next.trim());
    onclearfeedback();
  }

  function pickParent(picked: string) {
    cloneParent = picked;
    clonePath = rebaseClonePath(clonePath, picked, cloneUrl, clonePathManual);
    onclearfeedback();
  }
</script>

{#if !cloneAvailable}
  <InlineNotice tone="warning">
    {m.s8_add_repo_clone_unavailable()}
  </InlineNotice>
{/if}

{#if showStatus}
  <div
    class="space-y-2 rounded-lg border p-3 [overflow-anchor:none]"
    data-testid="add-repo-clone-status"
  >
    <ScrollArea
      bind:viewportRef={cloneDetails}
      class="max-h-24"
      type="auto"
      viewportClasses="overscroll-y-contain"
      viewportProps={{
        tabindex: 0,
        role: "region",
        "aria-label": m.s8_proj_clone_status(),
      }}
    >
      <div class="space-y-1.5 pr-3 wrap-anywhere">
        <p
          role={cloneFailed ? "alert" : "status"}
          class="text-sm"
          class:text-destructive={cloneFailed}
        >
          {statusText}
        </p>
        {#if statusPath}
          <p class="font-mono text-xs text-muted-foreground">
            {statusPath}
          </p>
        {/if}
      </div>
    </ScrollArea>
    {#if tracking}
      <div class="flex flex-wrap items-center gap-2">
        <Button
          type="button"
          variant="outline"
          size="sm"
          wrap
          disabled={submitting}
          onclick={onstoptracking}>{m.s8_proj_stop_tracking()}</Button
        >
        {#if showRegistrationRetry || error}
          <Button
            type="button"
            variant="outline"
            size="sm"
            wrap
            aria-disabled={retryUnavailable}
            onclick={onretry}
            >{showRegistrationRetry
              ? m.s8_add_repo_retry_registration()
              : m.s8_retry()}</Button
          >
        {/if}
      </div>
      <p class="text-xs text-muted-foreground">
        {m.s8_proj_stop_tracking_hint()}
      </p>
    {/if}
  </div>
{/if}

<fieldset disabled={locked || !cloneAvailable} class="min-w-0 space-y-4">
  <div class="space-y-2">
    <Label for="repository-clone-url">
      {m.s8_proj_form_git_url_label()}
    </Label>
    <Input
      id="repository-clone-url"
      mono
      value={cloneUrl}
      oninput={(event) => updateUrl(event.currentTarget.value)}
      onblur={() => {
        if (!clonePath.trim() && cloneUrl.trim()) {
          clonePath = suggestProjectClonePath(
            cloneParent || defaultCwd,
            cloneUrl,
          );
        }
      }}
      placeholder={m.s8_proj_form_git_url_placeholder()}
      required
      autocomplete="off"
      autocapitalize="off"
      autocorrect="off"
      spellcheck={false}
    />
  </div>
  <div class="space-y-2">
    <Label for="repository-clone-path">
      {m.s8_proj_form_clone_path_label()}
    </Label>
    <div class="flex min-w-0 gap-2">
      <Input
        id="repository-clone-path"
        mono
        value={clonePath}
        oninput={(event) => updatePath(event.currentTarget.value)}
        placeholder={defaultCwd}
        required
        autocomplete="off"
        autocapitalize="off"
        autocorrect="off"
        spellcheck={false}
      />
      <fieldset disabled={locked || !cloneAvailable}>
        <DirectoryPicker
          bind:value={() => browseBase, pickParent}
          endpoint="/projects/directories"
          baseUrl={targetBaseUrl}
        />
      </fieldset>
    </div>
  </div>
</fieldset>

<p class="text-sm text-muted-foreground">
  {m.s8_proj_form_clone_hint()}
</p>

<div class="flex justify-end gap-2">
  <Button
    type="button"
    variant="outline"
    disabled={dialogBusy}
    onclick={onclose}>{tracking ? m.s1_close() : m.s8_cancel()}</Button
  >
  <Button
    type="submit"
    disabled={locked ||
      !cloneAvailable ||
      !cloneUrl.trim() ||
      !clonePath.trim()}
    >{submitting || cloneActive
      ? m.s8_add_repo_cloning_ellipsis()
      : m.s8_add_repo_clone_submit()}</Button
  >
</div>
