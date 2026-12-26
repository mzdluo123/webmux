<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import {
    entries,
    fields,
    label,
    type Props,
  } from "../../hooks/terminal/tern-document.svelte";
  import { tone } from "./tern-view";
  import TernText from "./TernText.svelte";
  import TernIcon from "./TernIcon.svelte";
  let { agent: p, stats }: { agent: Props; stats: Props } = $props();
</script>

<div class="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
  {#if p.task}<div class="w-full text-sm text-foreground">
      <TernText value={p.task} />
    </div>{/if}
  {#if p.model}<span class="font-mono">{label(p.model)}</span>{/if}
  {#each entries(p.badges) as badge (badge)}
    <span class={tone(badge.tone)}>{label(badge.text)}</span>
  {/each}
  {#if stats.tools != null}<span
      class="inline-flex items-center gap-1"
      title={m.s3_tool_call()}
      ><TernIcon name="tool" />{label(stats.tools)}</span
    >{/if}
  {#if stats.tokens != null}<span
      class="inline-flex items-center gap-1"
      title={m.s3_usage_dialog_title()}
      ><TernIcon name="context" />{label(stats.tokens)}</span
    >{/if}
  {#if stats.contextLabel}<span title={m.s3_usage_context()}
      >{label(stats.contextLabel)}</span
    >{/if}
  {#if stats.cost != null}<span title={m.s3_usage_session_cost()}
      >${label(stats.cost)}</span
    >{/if}
  {#if p.tool}<span
      ><TernText value={fields(p.tool).intent ?? fields(p.tool).name} /></span
    >{/if}
</div>
