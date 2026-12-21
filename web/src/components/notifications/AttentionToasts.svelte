<script lang="ts">
  import IconX from "~icons/tabler/x";
  import { m } from "$lib/paraglide/messages.js";
  import { Badge } from "$lib/components/ui/badge";
  import { Button } from "$lib/components/ui/button";
  import { ListButton } from "$lib/components/ui/list-button";
  import {
    attentionToasts,
    dismissAttentionToast,
    setAttentionToastInteraction,
  } from "../../domains/notifications/attention-toast.svelte";
  import { openHostSession } from "../../hooks/shared/shell.svelte";
</script>

{#if attentionToasts.list.length > 0}
  <div
    class="pointer-events-none fixed top-12 right-3 z-50 flex w-[min(calc(100vw-1.5rem),22rem)] flex-col gap-2"
    role="region"
    aria-label={m.s2_toasts_region()}
    data-slot="attention-toasts"
  >
    {#each attentionToasts.list as toast (`${toast.hostId}:${toast.kind === "done" ? "group:done" : toast.sessionId}`)}
      <div
        class="pointer-events-auto flex items-start gap-2 rounded-lg border border-border bg-card p-3 text-sm text-card-foreground shadow-panel"
        role="status"
        data-slot="attention-toast"
        data-toast-session-id={toast.sessionId}
        data-kind={toast.kind}
        data-tone={toast.urgent ? "destructive" : "warning"}
        onpointerenter={() =>
          setAttentionToastInteraction(
            toast.sessionId,
            "pointer",
            true,
            toast.hostId,
          )}
        onpointerleave={() =>
          setAttentionToastInteraction(
            toast.sessionId,
            "pointer",
            false,
            toast.hostId,
          )}
        onfocusin={() =>
          setAttentionToastInteraction(
            toast.sessionId,
            "focus",
            true,
            toast.hostId,
          )}
        onfocusout={() =>
          setAttentionToastInteraction(
            toast.sessionId,
            "focus",
            false,
            toast.hostId,
          )}
      >
        <ListButton
          variant="content"
          class="flex min-w-0 flex-1 flex-col"
          aria-label={m.s2_toast_open_aria({
            title: toast.title,
            label: toast.label,
            detail: toast.detail,
          })}
          onclick={() => {
            dismissAttentionToast(toast.sessionId, toast.hostId);
            openHostSession(toast.hostId, { id: toast.sessionId });
          }}
        >
          <span class="flex min-w-0 max-w-full flex-wrap items-center gap-1.5">
            <Badge
              variant={toast.urgent ? "destructive" : "warning"}
              data-slot="attention-toast-badge"
            >
              <span
                class="size-1.5 shrink-0 rounded-full bg-current"
                aria-hidden="true"
              ></span>
              <span>{toast.label}</span>
              {#if toast.count > 1}<span aria-label={`×${toast.count}`}
                  >×{toast.count}</span
                >{/if}
            </Badge>
            <span class="min-w-0 truncate font-medium">{toast.title}</span>
          </span>
          <span class="text-xs text-muted-foreground">{toast.detail}</span>
        </ListButton>
        <Button
          variant="ghost"
          size="icon-sm"
          class="shrink-0"
          aria-label={m.s2_toast_dismiss_aria({ title: toast.title })}
          title={m.s2_toast_dismiss_title()}
          onclick={() => dismissAttentionToast(toast.sessionId, toast.hostId)}
          ><IconX aria-hidden="true" /></Button
        >
      </div>
    {/each}
  </div>
{/if}
