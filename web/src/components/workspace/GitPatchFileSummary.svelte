<script lang="ts">
  import { Badge } from "$lib/components/ui/badge";
  import { m } from "$lib/paraglide/messages.js";
  import type { GitPatchFile } from "../../contracts/schemas";
  import GitFileStatusIcon from "../shared/GitFileStatusIcon.svelte";

  let { file }: { file: GitPatchFile } = $props();

  const modeChange = $derived(
    file.oldMode && file.newMode && file.oldMode !== file.newMode
      ? `${file.oldMode} → ${file.newMode}`
      : "",
  );
  const modeLabel = $derived(
    modeChange === "100644 → 100755"
      ? "+x"
      : modeChange === "100755 → 100644"
        ? "−x"
        : modeChange,
  );
</script>

<GitFileStatusIcon status={file.status} />
<span class="min-w-0 flex-1 truncate font-mono text-xs" title={file.path}>
  {file.path}
</span>
{#if modeChange}
  <Badge
    variant="outline"
    class="shrink-0"
    title={m.s7_patch_mode_change({ change: modeChange })}
  >
    <span class="font-mono">{modeLabel}</span>
  </Badge>
{/if}
{#if file.binary}
  <Badge variant="secondary" class="shrink-0">{m.s7_binary_badge()}</Badge>
{:else}
  <span class="flex shrink-0 gap-1.5 font-mono text-xs tabular-nums">
    <span class="text-success">+{file.additions}</span>
    <span class="text-destructive">−{file.deletions}</span>
  </span>
{/if}
