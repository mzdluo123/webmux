<script lang="ts">
  import IconCopy from "~icons/tabler/copy";
  import { Button } from "$lib/components/ui/button";
  import { m } from "$lib/paraglide/messages.js";
  import { useCopied } from "../../hooks/shared/copied.svelte";

  let {
    text,
    label,
    revealOnFailure = false,
  }: {
    text: string;
    label: string;
    revealOnFailure?: boolean;
  } = $props();
  const feedback = useCopied();
</script>

<Button
  variant="outline"
  size="sm"
  type="button"
  onclick={() => void feedback.copy(text)}
>
  <IconCopy class="size-4" aria-hidden="true" />
  {label}
</Button>
<span class="text-xs empty:hidden" role="status"
  >{feedback.copied
    ? m.s1_copied()
    : feedback.failed
      ? m.s3_copy_failed_manual()
      : ""}</span
>
{#if revealOnFailure && feedback.failed}
  <code class="basis-full select-all break-all font-mono text-xs">{text}</code>
{/if}
