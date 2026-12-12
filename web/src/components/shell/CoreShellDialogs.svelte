<script lang="ts">
  import type { ShellDialogState } from "../../features/shell-controller.svelte";
  import type { Shell } from "../../hooks/shared/shell.svelte";
  import type { Repositories } from "../../hooks/workspace/repositories.svelte";
  import type { LaunchConfigs } from "../../hooks/settings/launch-configs.svelte";
  import type { Archived } from "../../hooks/sessions/archived.svelte";
  import { featureContributions } from "../../features/registry.svelte";
  import HostTargetSelect from "../shared/HostTargetSelect.svelte";
  import LazyDialog from "../shared/LazyDialog.svelte";
  import { m } from "$lib/paraglide/messages.js";

  let {
    shell,
    creating = $bindable(null),
    renaming = $bindable(null),
    closing = $bindable(null),
    forwarding = $bindable(false),
    repositories,
    launchConfigs,
    archived,
    onrefreshworktrees,
  }: Pick<
    ShellDialogState,
    "creating" | "renaming" | "closing" | "forwarding"
  > & {
    shell: Shell;
    repositories?: Repositories;
    launchConfigs?: LaunchConfigs;
    archived?: Archived;
    onrefreshworktrees: () => void;
  } = $props();
  const forward = featureContributions.entries.forward;

  function hostBaseUrl(hostId?: string | null): string | null {
    if (!hostId || hostId === shell.activeHostId) return null;
    return (
      shell.hostSources.find((source) => source.host.id === hostId)?.baseUrl ??
      null
    );
  }

  let createHostId = $state("");
  $effect(() => {
    if (creating) {
      createHostId = creating.hostId ?? shell.activeHostId;
    }
  });
  const createSource = $derived(
    shell.hostSources.find((source) => source.host.id === createHostId),
  );
  const createIsPeer = $derived(
    Boolean(createHostId && createHostId !== shell.activeHostId),
  );
  const createLaunchConfigs = $derived(
    createIsPeer && createSource
      ? { status: "ready" as const, configs: [...createSource.launchConfigs] }
      : (launchConfigs?.state ?? {
          status: "unavailable" as const,
          error: m.s1_launch_configs_unavailable(),
        }),
  );
  const createRepositories = $derived(
    createIsPeer && createSource
      ? [...createSource.repositories]
      : [...(repositories?.list ?? [])],
  );
  const createDefaultCwd = $derived(
    createIsPeer && createSource?.setup?.cwd
      ? createSource.setup.cwd
      : shell.setup.value.cwd,
  );
  const createHosts = $derived(shell.hostSources.map((source) => source.host));
</script>

{#if creating}
  {@const target = creating}
  {@const sameInitialHost = !target.hostId || target.hostId === createHostId}
  <LazyDialog
    load={() => import("../sessions/NewSessionDialog.svelte")}
    label={m.s1_new_session_form()}
    onclose={() => (creating = null)}
  >
    {#snippet children(page)}
      {#key createHostId}
        <page.default
          launchConfigs={createLaunchConfigs}
          repositories={createRepositories}
          defaultCwd={createDefaultCwd}
          baseUrl={hostBaseUrl(createHostId)}
          targetHostId={createHostId}
          entry={sameInitialHost ? target.entry : undefined}
          scope={sameInitialHost ? target.scope : undefined}
          selectedRepositoryId={createIsPeer
            ? "all"
            : (repositories?.choice ?? "all")}
          intent={sameInitialHost && target.entry?.kind === "new-worktree"
            ? "worktree"
            : "session"}
          onchange={() => {
            onrefreshworktrees();
            void shell.refreshAllRepositories(true);
          }}
          onworktreecreated={(tree) => {
            if (createIsPeer) return;
            const workspace = featureContributions.entries.workspace;
            if (!workspace || !repositories)
              throw new Error(m.s1_workspace_not_enabled());
            workspace.pinCreatedWorktree(repositories.list, tree);
          }}
          onworktreeremoved={(tree) => {
            if (createIsPeer) return;
            featureContributions.entries.workspace?.worktreePins.remove(
              tree.repositoryId,
              [tree.id],
            );
          }}
          onclose={() => (creating = null)}
        >
          {#snippet hostHeader()}
            {#if createHosts.length > 1}
              <HostTargetSelect
                hosts={createHosts}
                value={createHostId}
                onchange={(next) => (createHostId = next)}
              />
            {/if}
          {/snippet}
        </page.default>
      {/key}
    {/snippet}
  </LazyDialog>
{/if}
{#if forwarding && forward}
  <LazyDialog
    load={forward.dialog}
    label={m.s1_port_forwarding()}
    onclose={() => (forwarding = false)}
  >
    {#snippet children(page)}<page.default
        sessions={[...shell.sessions.sessions]}
        detection={shell.setup.value.portDetection}
        hostSources={shell.hostSources}
        initialHostId={typeof forwarding === "string"
          ? forwarding
          : shell.activeHostId}
        onclose={() => (forwarding = false)}
      />{/snippet}
  </LazyDialog>
{/if}
{#if renaming}
  {@const target = renaming}
  <LazyDialog
    load={() => import("../sessions/RenameSessionDialog.svelte")}
    label={m.s3_rename_title()}
    onclose={() => (renaming = null)}
  >
    {#snippet children(page)}<page.default
        session={target.session}
        baseUrl={hostBaseUrl(target.hostId)}
        onclose={() => (renaming = null)}
      />{/snippet}
  </LazyDialog>
{/if}
{#if closing}
  {@const target = closing}
  {@const targetHostId = target.hostId ?? shell.activeHostId}
  <LazyDialog
    load={() => import("../sessions/CloseSessionDialog.svelte")}
    label={m.s1_close_session()}
    onclose={() => (closing = null)}
  >
    {#snippet children(page)}<page.default
        session={target.session}
        baseUrl={hostBaseUrl(target.hostId)}
        onremoved={() => {
          if (
            targetHostId === shell.activeHostId &&
            !target.session.views.includes("chat")
          )
            shell.drafts.remove(target.session.id);
          shell.archiveSignal.emit(target.session.id);
        }}
        onarchived={(session) => {
          if (targetHostId === shell.activeHostId) {
            if (archived) void archived.refresh();
          } else {
            void shell.refreshHostArchived(targetHostId);
          }
          shell.archiveSignal.emit(session.id);
        }}
        onclose={() => (closing = null)}
      />{/snippet}
  </LazyDialog>
{/if}
