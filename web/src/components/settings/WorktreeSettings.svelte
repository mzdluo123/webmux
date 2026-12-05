<script lang="ts">
  import * as Card from "$lib/components/ui/card";
  import { Label } from "$lib/components/ui/label";
  import { Switch } from "$lib/components/ui/switch";
  import { m } from "$lib/paraglide/messages.js";
  import {
    changeSettings,
    settings,
  } from "../../domains/settings/settings.svelte";

  const mode = $derived(settings.values.worktreeClone);
</script>

<Card.Root flat id="worktree-settings" class="scroll-mt-4">
  <Card.Header
    ><Card.Title>{m.worktree_settings_title()}</Card.Title></Card.Header
  >
  <Card.Content>
    <div class="flex items-center justify-between gap-3">
      <Label for="worktree-clone">{m.worktree_clone_label()}</Label>
      <Switch
        id="worktree-clone"
        checked={mode === "enabled"}
        disabled={!settings.ready}
        aria-describedby="worktree-clone-help"
        onCheckedChange={(enabled) =>
          changeSettings({ worktreeClone: enabled ? "enabled" : "disabled" })}
      />
    </div>
    <p id="worktree-clone-help" class="text-xs text-muted-foreground">
      {mode === "unsupported"
        ? m.worktree_clone_unsupported()
        : mode === "unknown"
          ? m.worktree_clone_unknown()
          : m.worktree_clone_help()}
    </p>
  </Card.Content>
</Card.Root>
