<script lang="ts">
  import { onMount, untrack } from "svelte";
  import AddRepositoryDialog from "../src/components/workspace/AddRepositoryDialog.svelte";
  import { Button } from "../src/lib/components/ui/button";
  import {
    resetFeatureCapabilities,
    setFeatureCapabilities,
  } from "../src/platform/feature-host.svelte";

  let {
    scene = "local",
  }: {
    scene?: "local" | "git" | "unavailable";
  } = $props();

  const initial = untrack(() => scene);
  let open = $state(true);
  let ready = $state(false);

  onMount(() => {
    setFeatureCapabilities({
      version: 2,
      features: [
        { id: "workspace", enabled: true, status: "ready" },
        { id: "files", enabled: true, status: "ready" },
      ],
      capabilities: [
        { id: "workspace.manage", available: true },
        { id: "workspace.projects", available: true },
        {
          id: "workspace.clone",
          available: initial !== "unavailable",
          ...(initial === "unavailable"
            ? { reason: "command_unavailable" as const }
            : {}),
        },
        { id: "files.upload", available: true },
      ],
    });
    ready = true;
    return () => {
      resetFeatureCapabilities();
    };
  });
</script>

<div class="p-4">
  <Button variant="outline" onclick={() => (open = true)}>打开添加仓库</Button>
  {#if ready && open}
    <AddRepositoryDialog
      defaultCwd="/home/demo/sources"
      initialMode={initial === "local" ? "local" : "git"}
      onchange={() => {}}
      onclose={() => (open = false)}
    />
  {/if}
</div>
