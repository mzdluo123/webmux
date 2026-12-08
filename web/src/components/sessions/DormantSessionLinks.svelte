<script lang="ts">
  import { Button } from "$lib/components/ui/button";
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import * as Item from "$lib/components/ui/item";
  import { m } from "$lib/paraglide/messages.js";
  import { errorMessage } from "../../platform/error";
  import { recordTitle } from "../../domains/sessions/archived";
  import type { ArchivedSession } from "../../contracts/schemas";
  import HybridRecordHints from "./HybridRecordHints.svelte";

  let {
    records,
    onarchive,
  }: {
    records: ArchivedSession[];
    onarchive?: (id: string) => Promise<unknown>;
  } = $props();

  let busy = $state("");
  let error = $state("");

  async function archive(record: ArchivedSession) {
    if (!onarchive) return;
    busy = record.id;
    error = "";
    try {
      await onarchive(record.id);
    } catch (err) {
      error = m.s3_archive_failed({
        title: recordTitle(record),
        error: errorMessage(err),
      });
    } finally {
      busy = "";
    }
  }
</script>

{#if records.length}
  {#if error}<InlineNotice tone="danger">{error}</InlineNotice>{/if}
  <Item.Group aria-label={m.sessions_resume_on_open()}>
    {#each records as record (record.id)}
      <Item.Root variant="divided" size="flush" data-dormant-id={record.id}>
        <a
          href={`/s/${record.id}`}
          aria-label={recordTitle(record)}
          class={[
            "group flex min-w-0 flex-1 items-center gap-3 rounded-sm py-2.5 pl-3 outline-none focus-visible:ring-2 focus-visible:ring-ring",
            !onarchive && "pr-3",
          ]}
        >
          <Item.Content class="min-w-0">
            <Item.Title>
              <span class="truncate group-hover:underline"
                >{recordTitle(record)}</span
              >
            </Item.Title>
            <Item.Description>
              <span class="block truncate"
                >{record.agent.title} · {record.cwd}</span
              >
            </Item.Description>
            <HybridRecordHints {record} />
          </Item.Content>
          <Item.Description class="shrink-0"
            >{m.sessions_resume_on_open()}</Item.Description
          >
        </a>
        {#if onarchive}
          <Item.Actions class="shrink-0 pr-3">
            <Button
              variant="outline"
              size="sm"
              disabled={busy === record.id}
              aria-label={m.s3_archive_named({ title: recordTitle(record) })}
              onclick={() => void archive(record)}>{m.s3_archive()}</Button
            >
          </Item.Actions>
        {/if}
      </Item.Root>
    {/each}
  </Item.Group>
{/if}
