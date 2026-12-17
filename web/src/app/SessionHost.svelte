<script lang="ts">
  import type { Snippet } from "svelte";
  import type { SessionManager } from "../hooks/shared/session-manager.svelte";
  import type { SessionCacheTier } from "../domains/sessions/session-cache";
  import type * as TerminalModule from "../pages/Terminal.svelte";
  import { Button } from "$lib/components/ui/button";
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import { m } from "$lib/paraglide/messages.js";
  let {
    manager,
    sessionId,
    pageLabel,
    loader,
    renderPage,
  }: {
    manager: SessionManager;
    sessionId: string;
    pageLabel: string;
    loader: {
      module: typeof TerminalModule | undefined;
      error: string;
      retry: () => void;
    };
    renderPage: Snippet<
      [typeof TerminalModule, string, boolean, SessionCacheTier]
    >;
  } = $props();
  const failed = $derived(manager.failed || Boolean(loader.error));
</script>

{#if loader.module}
  {#each manager.pages as page (page.key + ":" + manager.version(page.id))}
    {#if !page.active || !manager.failed}
      {@render renderPage(loader.module, page.id, page.active, page.tier)}
    {/if}
  {/each}
{/if}
{#if sessionId && (!loader.module || manager.activeId !== sessionId || failed)}
  <main class="mx-auto max-w-xl space-y-3 p-6" aria-busy={!failed}>
    {#if failed}
      <InlineNotice tone="warning"
        >{m.s1_page_load_failed({ label: pageLabel })}</InlineNotice
      >
      <Button
        onclick={() => {
          if (manager.failed) manager.retry();
          else loader.retry();
        }}>{m.s3_retry()}</Button
      >
    {:else}
      <InlineNotice>{m.s1_loading_target({ label: pageLabel })}</InlineNotice>
    {/if}
  </main>
{/if}
