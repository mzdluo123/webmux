<script lang="ts">
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import { m } from "$lib/paraglide/messages.js";
  import type { SessionInfo } from "../../contracts/schemas";
  import { sessionUnread } from "../../domains/sessions/session-unread.svelte";

  let { session }: { session: Pick<SessionInfo, "id" | "unread"> } = $props();
</script>

<DropdownMenu.Item onSelect={() => void sessionUnread.toggle(session)}>
  {session.unread ? m.session_mark_read() : m.session_mark_unread()}
</DropdownMenu.Item>
