<script lang="ts">
  import type { HTMLTextareaAttributes } from "svelte/elements";
  import { Textarea } from "$lib/components/ui/textarea";
  import { m } from "$lib/paraglide/messages.js";
  import type { FirstMessage } from "../../hooks/sessions/first-message.svelte";
  import type { ChatUploads } from "../../hooks/shared/upload.svelte";
  import ChatAttachmentList from "../chat/ChatAttachmentList.svelte";
  import ChatUploadButton from "../chat/ChatUploadButton.svelte";
  import FileDropZone from "../shared/FileDropZone.svelte";
  import FileUploadProgress from "../shared/FileUploadProgress.svelte";

  // The new-session dialog's message box with its attachments. Loaded with
  // the files feature; without it the dialog shows a plain text box.
  let {
    message,
    uploads,
    disabled,
    textareaProps,
  }: {
    message: FirstMessage;
    uploads: ChatUploads;
    disabled: boolean;
    /** The label, help and placeholder shared with the plain text box. */
    textareaProps: Omit<HTMLTextareaAttributes, "value">;
  } = $props();
  const alert = $derived(
    message.error || (message.unavailable ? message.problem : ""),
  );
</script>

<FileDropZone
  class="relative min-w-0 rounded-md border border-input bg-card transition-colors has-[textarea:focus]:border-ring has-[textarea:focus]:ring-1 has-[textarea:focus]:ring-ring/50"
  {uploads}
  blocked={disabled || !!message.unavailable}
  label={m.s1_drop_to_attach_message()}
>
  <ChatAttachmentList {uploads} {disabled} />
  <div class="px-2 pt-1">
    <Textarea
      variant="bare"
      class="min-h-14 resize-none"
      {disabled}
      bind:value={message.prompt}
      onpaste={(event) => message.paste(event)}
      {...textareaProps}
    />
  </div>
  {#if uploads.progress}<FileUploadProgress
      progress={uploads.progress}
      cancel={() => uploads.cancel()}
      variant="card"
    />{/if}
  <div class="flex min-w-0 items-center gap-1 px-1 pb-1">
    <ChatUploadButton {uploads} {disabled} unavailable={message.unavailable} />
    {#if !alert}
      <span
        class={[
          "min-w-0 text-xs text-muted-foreground",
          !message.unavailable && "max-sm:hidden",
        ]}>{message.unavailable || m.s3_first_msg_attach_hint()}</span
      >
    {/if}
  </div>
</FileDropZone>
{#if alert}
  <p role="alert" class="text-sm text-destructive">{alert}</p>
{:else if message.problem}
  <p role="status" class="text-sm text-muted-foreground">{message.problem}</p>
{/if}
