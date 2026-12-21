<script lang="ts">
  import App from "../../src/App.svelte";
  import ShellLayout from "../../src/routes/(shell)/+layout.svelte";
  import StandaloneLayout from "../../src/routes/(standalone)/+layout.svelte";

  let { standalone = false }: { standalone?: boolean } = $props();
</script>

<App>
  {#if standalone}
    <StandaloneLayout />
  {:else}
    <ShellLayout />
  {/if}
</App>
