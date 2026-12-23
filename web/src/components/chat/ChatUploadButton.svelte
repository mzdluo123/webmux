<script lang="ts">
  import { m } from "$lib/paraglide/messages.js";
  import IconPaperclip from "~icons/tabler/paperclip";
  import { Button } from "$lib/components/ui/button";
  import type { ChatUploads } from "../../hooks/shared/upload.svelte";
  import UploadFileInput from "../shared/UploadFileInput.svelte";

  // The input card's "上传文件" button and its hidden file picker, shared by
  // the chat composer and quick start. The chosen files become attachments
  // of the next message.
  let {
    uploads,
    disabled,
    unavailable = "",
  }: {
    uploads: ChatUploads;
    disabled: boolean;
    /** Why uploads are refused; "" when they are possible. */
    unavailable?: string;
  } = $props();
  let fileInput = $state<{ open(): void }>();
</script>

<span class="inline-flex min-w-0 items-center gap-1.5">
  <Button
    variant="ghost"
    size="icon"
    aria-label={m.s3_upload_file()}
    title={unavailable || m.s3_upload_file()}
    disabled={disabled || uploads.progress !== null || !!unavailable}
    onclick={() => fileInput?.open()}
    ><IconPaperclip aria-hidden="true" /></Button
  >
  {#if unavailable}
    <span class="max-w-48 wrap-anywhere text-xs text-body" role="status"
      >{unavailable}</span
    >
  {/if}
</span>
<UploadFileInput bind:this={fileInput} upload={uploads.uploadFiles} />
