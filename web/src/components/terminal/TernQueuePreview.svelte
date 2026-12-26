<script lang="ts">
  import { ListButton } from "$lib/components/ui/list-button";
  import { label } from "../../hooks/terminal/tern-document.svelte";
  import TernText from "./TernText.svelte";

  let { value }: { value: unknown } = $props();
  let expanded = $state(false);
</script>

<ListButton
  variant="compact-row"
  title={label(value)}
  aria-expanded={expanded}
  onclick={() => (expanded = !expanded)}
>
  <span class={expanded ? "wrap-anywhere whitespace-pre-wrap" : "truncate"}>
    <TernText {value} />
  </span>
</ListButton>
