<script lang="ts">
  import { untrack } from "svelte";
  import { m } from "$lib/paraglide/messages.js";
  import { errorMessage } from "../../platform/error";
  import { api, hostApi } from "../../platform/api";
  import {
    RegisterRepositoryRequestSchema,
    RepositorySchema,
  } from "../../contracts/schemas";
  import { Button } from "$lib/components/ui/button";
  import { Input } from "$lib/components/ui/input";
  import { Label } from "$lib/components/ui/label";
  import { getFeatureContributions } from "../../features/context";
  import type { HostSidebarSource } from "../../hooks/shared/shell.svelte";
  import HostTargetSelect from "../shared/HostTargetSelect.svelte";
  const DirectoryPicker = getFeatureContributions().creation.DirectoryPicker;
  import { ResponsiveDialog } from "$lib/components/ui/responsive-dialog";

  let {
    defaultCwd,
    hostSources,
    initialHostId,
    onclose,
    onchange,
  }: {
    defaultCwd: string;
    hostSources?: readonly HostSidebarSource[];
    initialHostId?: string;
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
    selectedSource && !selectedSource.isActive ? selectedSource.baseUrl : null,
  );
  const targetDefaultCwd = $derived(selectedSource?.setup?.cwd ?? defaultCwd);

  let path = $state("");
  let busy = $state(false);
  let error = $state("");

  async function add() {
    busy = true;
    error = "";
    try {
      if (targetBaseUrl) {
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
      error = errorMessage(err);
    } finally {
      busy = false;
    }
  }
</script>

<ResponsiveDialog
  title={m.s8_add_repo_title()}
  description={m.s8_add_repo_desc()}
  {onclose}
  {busy}
>
  <form
    class="space-y-4"
    onsubmit={(event) => {
      event.preventDefault();
      void add();
    }}
  >
    {#if hosts.length > 1}
      <div class="space-y-2">
        <Label>{m.host_target_label()}</Label>
        <HostTargetSelect
          {hosts}
          value={selectedHostId}
          disabled={busy}
          onchange={(next) => {
            selectedHostId = next;
            path = "";
            error = "";
          }}
        />
      </div>
    {/if}
    <div class="space-y-2">
      <Label for="repository-path">{m.s8_add_repo_dir_label()}</Label>
      <div class="flex gap-2">
        <Input
          id="repository-path"
          bind:value={path}
          placeholder={targetDefaultCwd}
          required
          autocomplete="off"
          autocapitalize="off"
          autocorrect="off"
          spellcheck={false}
        />
        {#if DirectoryPicker}<DirectoryPicker
            bind:value={path}
            baseUrl={targetBaseUrl}
          />{/if}
      </div>
    </div>
    <p class="text-sm text-muted-foreground">
      {m.s8_add_repo_not_git_hint()}
    </p>
    {#if error}<p role="alert" class="break-all text-sm text-destructive">
        {error}
      </p>{/if}
    <div class="flex justify-end gap-2">
      <Button type="button" variant="outline" disabled={busy} onclick={onclose}
        >{m.s8_cancel()}</Button
      >
      <Button type="submit" disabled={busy || !path}
        >{busy ? m.s8_adding_ellipsis() : m.s8_add_repo_title()}</Button
      >
    </div>
  </form>
</ResponsiveDialog>
