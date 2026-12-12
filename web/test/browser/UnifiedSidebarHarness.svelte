<script lang="ts">
  import type { ComponentProps } from "svelte";
  import { provideSidebarProjectAvatars } from "../../src/hooks/shared/sidebar-project-avatars";
  import WorkbenchSidebarSessions from "../../src/components/shell/WorkbenchSidebarSessions.svelte";

  provideSidebarProjectAvatars();
  let props: ComponentProps<typeof WorkbenchSidebarSessions> = $props();
</script>

<WorkbenchSidebarSessions {...props} />
