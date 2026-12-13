<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import * as AlertDialog from "$lib/components/ui/alert-dialog";
  import { Button } from "$lib/components/ui/button";
  import * as Card from "$lib/components/ui/card";
  import { Switch } from "$lib/components/ui/switch";
  import {
    browserDraftStorage,
    browserDraftSummary,
    clearAllBrowserDrafts,
  } from "../../domains/terminal/draft-storage";
  import { hostCatalog } from "../../hooks/shared/hosts.svelte";
  import SettingRow from "./SettingRow.svelte";

  const draftStorage = browserDraftStorage();
  let keepDrafts = $state(draftStorage.enabled);
  let summary = $state(browserDraftSummary());
  let clearDraftsOpen = $state(false);

  function refreshCounts() {
    keepDrafts = draftStorage.enabled;
    summary = browserDraftSummary();
  }
</script>

<Card.Root flat id="drafts" class="scroll-mt-4">
  <Card.Header>
    <Card.Title>{m.s1_settings_nav_drafts()}</Card.Title>
    <Card.Description>{m.s1_drafts_card_desc()}</Card.Description>
  </Card.Header>
  <Card.Content>
    <SettingRow
      label={m.s1_keep_local_drafts()}
      forId="keep-drafts"
      description={hostCatalog.multiHost
        ? m.settings_drafts_all_hosts_help()
        : m.s1_keep_local_drafts_help()}
      inline
    >
      {#snippet control()}
        <Switch
          id="keep-drafts"
          checked={keepDrafts}
          onCheckedChange={(checked) => {
            draftStorage.setEnabled(checked);
            refreshCounts();
          }}
        />
      {/snippet}
    </SettingRow>
    <div
      class="flex flex-wrap items-center justify-between gap-3 pt-3.5 text-sm"
    >
      <span role="status" class="text-muted-foreground"
        >{m.s1_saved_drafts_summary({
          drafts: String(summary.drafts),
          scratch: String(summary.scratch),
        })}</span
      >
      <Button
        variant="outline"
        size="sm"
        disabled={!summary.drafts && !summary.scratch}
        onclick={() => (clearDraftsOpen = true)}
        >{m.s1_clear_local_drafts()}</Button
      >
    </div>
  </Card.Content>
</Card.Root>

<AlertDialog.Root bind:open={clearDraftsOpen}>
  <AlertDialog.Content>
    <AlertDialog.Header>
      <AlertDialog.Title>{m.s1_clear_drafts_confirm_title()}</AlertDialog.Title>
      <AlertDialog.Description
        >{m.s1_clear_drafts_confirm_desc()}</AlertDialog.Description
      >
    </AlertDialog.Header>
    <AlertDialog.Footer>
      <AlertDialog.Cancel>{m.s1_cancel()}</AlertDialog.Cancel>
      <AlertDialog.Action
        variant="destructive"
        onclick={() => {
          clearAllBrowserDrafts();
          refreshCounts();
          clearDraftsOpen = false;
        }}>{m.s1_confirm_clear()}</AlertDialog.Action
      >
    </AlertDialog.Footer>
  </AlertDialog.Content>
</AlertDialog.Root>
