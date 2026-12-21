<script lang="ts">
  import type { Snippet } from "svelte";
  import { Button } from "$lib/components/ui/button";
  import { InlineNotice } from "$lib/components/ui/inline-notice";
  import { m } from "$lib/paraglide/messages.js";

  let { children }: { children: Snippet } = $props();
  let reference = $state("");

  function report() {
    reference = `WM-${Date.now().toString(36).toUpperCase()}`;
    // Render errors can include terminal contents or credentials.
    console.error("WebMux render failure", reference);
  }
</script>

<svelte:boundary onerror={report}>
  {@render children()}
  {#snippet failed(_error, reset)}
    <div class="mx-auto w-full max-w-xl p-4">
      <InlineNotice tone="danger">
        {m.feedback_render_failure({ reference })}
        {#snippet actions()}
          <Button variant="outline" size="sm-touch" onclick={() => reset()}
            >{m.s3_retry()}</Button
          >
          <Button
            variant="ghost"
            size="sm-touch"
            onclick={() => location.assign("/")}
            >{m.s1_back_to_sessions()}</Button
          >
        {/snippet}
      </InlineNotice>
    </div>
  {/snippet}
</svelte:boundary>
