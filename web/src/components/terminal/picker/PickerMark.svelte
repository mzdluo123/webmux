<script lang="ts">
  import IconGrid from "~icons/tabler/layout-grid";
  import IconOpenAI from "~icons/tabler/brand-openai";
  import IconGemini from "~icons/tabler/brand-google-gemini";
  import IconClaude from "~icons/tabler/brand-claude";
  import IconDeepseek from "~icons/tabler/brand-deepseek";
  import IconGithub from "~icons/tabler/brand-github";
  import {
    fields,
    label,
    type Props,
  } from "../../../hooks/terminal/tern-document.svelte";
  import TernIcon from "../TernIcon.svelte";

  let { item }: { item: Props } = $props();
  const mark = $derived(fields(item.mark));
  const icon = $derived(label(mark.icon ?? item.icon));
  const initials = $derived(label(mark.text));
</script>

<span
  class="inline-flex size-6 shrink-0 items-center justify-center rounded-sm bg-muted text-xs font-semibold text-muted-foreground"
  title={label(mark.seed) || undefined}
  aria-hidden="true"
>
  {#if icon === "provider:openai" || icon === "provider:openai-codex"}
    <IconOpenAI class="size-4" />
  {:else if icon === "provider:anthropic"}
    <IconClaude class="size-4 text-warning" />
  {:else if icon === "provider:google"}
    <IconGemini class="size-4 text-info" />
  {:else if icon === "provider:deepseek"}
    <IconDeepseek class="size-4 text-info" />
  {:else if icon === "provider:github-copilot"}
    <IconGithub class="size-4" />
  {:else if initials}
    <span class="truncate">{initials}</span>
  {:else if icon}
    <TernIcon name={icon} />
  {:else}
    <IconGrid class="size-4" />
  {/if}
</span>
