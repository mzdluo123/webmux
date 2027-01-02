<script lang="ts">
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import { Input } from "$lib/components/ui/input";
  import { Label } from "$lib/components/ui/label";
  import { ScrollArea } from "$lib/components/ui/scroll-area";
  import { m } from "$lib/paraglide/messages.js";
  import type { GitForcePushPreview } from "../../contracts/schemas";
  import type { GitRemoteUpdateController } from "../../hooks/workspace/git-remote-update-controller.svelte";
  import BranchCommitList from "./BranchCommitList.svelte";
  import GitRemoteTargetSummary from "./GitRemoteTargetSummary.svelte";
  import GitRemoteUpdateConfirmations from "./GitRemoteUpdateConfirmations.svelte";
  import PreviewIssues from "./PreviewIssues.svelte";

  let {
    update,
    preview,
  }: {
    update: GitRemoteUpdateController;
    preview: GitForcePushPreview;
  } = $props();

  const uid = $props.id();
  const name = $derived(`${preview.remote}/${preview.target}`);
  const from = $derived(preview.expectedOid.slice(0, 8));
  const to = $derived(preview.commit.slice(0, 8));
  const editable = $derived(preview.blockers.length === 0);
  const tags = $derived(
    preview.tags.join("、") +
      (preview.tagsMore > 0
        ? m.s6_force_tags_more({ count: String(preview.tagsMore) })
        : ""),
  );
</script>

<PreviewIssues blockers={preview.blockers} warnings={[]} />
{#if editable}
  <InlineNotice tone="danger">
    {preview.replaced
      ? m.s6_force_risk({ name, count: String(preview.replaced.total) })
      : m.s6_force_risk_unknown({ name })}
  </InlineNotice>
{/if}
<PreviewIssues blockers={[]} warnings={preview.warnings} />

{#if preview.remote}
  <GitRemoteTargetSummary
    {preview}
    change={{
      label: m.s6_force_change(),
      value: `${from} → ${to}`,
    }}
  />
{/if}

{#if editable}
  <div class="grid min-w-0 gap-3 sm:grid-cols-2">
    <div
      class="min-w-0 surface-panel p-3"
      data-testid="git-force-push-replaced"
    >
      {#if preview.replaced}
        <ScrollArea viewportClasses="max-h-56" viewportProps={{ tabindex: 0 }}>
          <BranchCommitList
            title={m.s6_force_replaced_title()}
            commits={preview.replaced}
          />
        </ScrollArea>
      {:else}
        <h4 class="text-xs font-medium">{m.s6_force_replaced_title()}</h4>
        <p class="mt-1.5 text-sm text-destructive">
          {m.s6_force_replaced_unknown({ oid: from })}
        </p>
      {/if}
    </div>
    <div class="min-w-0 surface-panel p-3" data-testid="git-force-push-pushing">
      <ScrollArea viewportClasses="max-h-56" viewportProps={{ tabindex: 0 }}>
        <BranchCommitList
          title={m.s6_force_pushing_title()}
          commits={preview.pushing}
        />
      </ScrollArea>
    </div>
  </div>
  <p class="text-xs text-muted-foreground">
    {tags ? m.s6_force_tags({ tags }) : m.s6_force_no_tags()}
  </p>
  <InlineNotice tone="info">
    {m.s6_force_lease({ oid: from })}
    {preview.replaced
      ? m.s6_remote_update_recovery({ oid: from })
      : m.s6_remote_update_no_recovery({ oid: from })}
  </InlineNotice>

  <GitRemoteUpdateConfirmations
    {update}
    sessions={preview.sessions}
    sessionLabel={m.s6_force_session_ack({
      count: String(preview.sessions.length),
    })}
    lossLabel={m.s6_force_unknown_ack({ oid: from })}
    label={m.s6_force_ack({ name, from, to })}
  />
  {#if update.mustTypeName}
    <div class="space-y-1.5 surface-panel p-3">
      <Label for={`${uid}-name`}>
        {m.s6_force_type_name({ branch: preview.target })}
      </Label>
      <Input
        id={`${uid}-name`}
        mono
        value={update.branchName}
        disabled={update.dialog.submitting}
        autocomplete="off"
        autocapitalize="off"
        spellcheck={false}
        data-testid="git-force-push-branch-name"
        oninput={(event) => update.setBranchName(event.currentTarget.value)}
      />
    </div>
  {/if}
{/if}
