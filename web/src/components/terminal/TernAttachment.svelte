<script lang="ts">
  import { Button } from "$lib/components/ui/button";
  import { ListButton } from "$lib/components/ui/list-button";
  import { m } from "$lib/paraglide/messages.js";
  import File from "~icons/tabler/file";
  import Photo from "~icons/tabler/photo";
  import Movie from "~icons/tabler/movie";
  import Music from "~icons/tabler/music";
  import FileText from "~icons/tabler/file-text";
  import Pdf from "~icons/tabler/file-type-pdf";
  import Download from "~icons/tabler/download";
  import Retry from "~icons/tabler/refresh";
  import X from "~icons/tabler/x";
  import {
    entries,
    label,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import {
    attachmentMeta,
    type mediaTarget,
  } from "../../domains/terminal/tern-media";
  import type { TernView } from "./tern-view";
  import TernIcon from "./TernIcon.svelte";
  import TernFile from "./TernFile.svelte";
  let {
    node,
    view,
    target,
    src,
  }: {
    node: TernNode;
    view: TernView;
    target: ReturnType<typeof mediaTarget>;
    src?: string;
  } = $props();
  const p = $derived(node.props);
  const name = $derived(label(p.name) || label(p.path));
  const tile = $derived(p.variant === "tile");
  const pill = $derived(p.variant === "pill");
  const busy = $derived(p.state === "uploading" || p.state === "processing");
  const failed = $derived(p.state === "error");
  const progress = $derived(
    typeof p.progress === "number"
      ? Math.min(1, Math.max(0, p.progress))
      : undefined,
  );
  const ext = $derived(label(p.ext));
  const mime = $derived(label(p.mime));
  const meta = $derived(
    failed
      ? label(p.error) || m.s4_tern_upload_failed()
      : busy
        ? [
            p.state === "uploading" ? m.s4_tern_uploading() : m.s1_processing(),
            progress === undefined ? "" : `${Math.round(progress * 100)}%`,
          ]
            .filter(Boolean)
            .join(" · ")
        : label(p.meta) || attachmentMeta(name, ext, mime, p.size),
  );
  const Icon = $derived.by(() => {
    const type = attachmentMeta(name, ext, mime, undefined);
    if (
      /^(PNG|JPE?G|WEBP|GIF|SVG|BMP|AVIF)$/.test(type) ||
      mime.startsWith("image/")
    )
      return Photo;
    if (/^(MP3|OGG|FLAC|WAV|M4A)$/.test(type) || mime.startsWith("audio/"))
      return Music;
    if (/^(MP4|WEBM|MOV|MKV)$/.test(type) || mime.startsWith("video/"))
      return Movie;
    if (type === "PDF" || mime === "application/pdf") return Pdf;
    if (/^(TXT|MD|CSV|JSON)$/.test(type) || mime.startsWith("text/"))
      return FileText;
    return File;
  });
  const actions = $derived.by(() => {
    const list = tile
      ? []
      : entries(p.actions).filter((item) => label(item.act));
    if (failed && !list.some((item) => item.act === "retry"))
      list.push({ act: "retry", title: m.s5_retry() });
    if (p.removable && !list.some((item) => item.act === "remove"))
      list.push({
        act: "remove",
        title: busy ? m.s4_tern_cancel_upload() : m.s3_confirm_remove(),
      });
    return list;
  });
  let broken = $state<string>();
  let removed = $state(false);
  function send(act: string) {
    if (
      view.writable &&
      view.send(node, { ev: "action", act }) &&
      act === "remove"
    )
      removed = true;
  }
</script>

{#snippet content()}
  <span class={["flex min-w-0 items-center gap-2", tile && "flex-col"]}>
    {#if !pill && src && src !== broken}<img
        {src}
        alt=""
        class={[
          "shrink-0 rounded-sm object-cover",
          tile ? "size-17" : "size-9",
        ]}
        onerror={() => (broken = src)}
      />
    {:else}<span
        class={[
          "grid shrink-0 place-items-center text-muted-foreground",
          tile ? "size-17" : pill ? "size-4" : "size-9",
        ]}><Icon class={tile ? "size-6" : "size-4"} aria-hidden="true" /></span
      >{/if}
    <span class="min-w-0">
      <span
        class={["block truncate text-sm", busy && "motion-safe:animate-pulse"]}
        >{name}</span
      >
      {#if meta && (failed || (!pill && !tile))}<span
          class={[
            "block text-xs wrap-anywhere",
            failed ? "text-destructive" : "text-muted-foreground",
          ]}>{meta}</span
        >{/if}
    </span>
  </span>
{/snippet}
{#snippet chip(load?: () => void)}
  {@const title = [name, meta, target?.path || target?.href]
    .filter(Boolean)
    .join(" · ")}
  <div
    class={[
      "relative flex max-w-full min-w-0 items-center gap-1 overflow-hidden border px-2 py-1",
      tile
        ? "w-24 flex-col rounded-md"
        : pill
          ? "w-fit rounded-lg"
          : "w-fit rounded-md",
      failed && "border-destructive",
      removed && "opacity-50",
    ]}
  >
    {#if target?.href || (load && view.sessionId)}
      <ListButton
        variant="content"
        class="min-w-0"
        aria-label={name}
        {title}
        href={target?.href}
        target={target?.href ? "_blank" : undefined}
        rel="noopener noreferrer"
        onclick={load}>{@render content()}</ListButton
      >
    {:else}<span class="min-w-0" {title}>{@render content()}</span>{/if}
    {#each actions as item (item)}
      {@const act = label(item.act)}
      {@const icon = label(item.icon) || act}
      {@const description =
        label(item.title) || act.charAt(0).toUpperCase() + act.slice(1)}
      <Button
        variant="ghost"
        size="icon-touch-sm"
        class={tile && act === "remove" ? "absolute top-0 right-0" : undefined}
        title={description}
        aria-label={description}
        disabled={!view.writable || !!p.disabled || removed}
        onclick={() => send(act)}
      >
        {#if icon === "retry"}<Retry
            aria-hidden="true"
          />{:else if icon === "remove"}<X
            aria-hidden="true"
          />{:else if icon === "download"}<Download
            aria-hidden="true"
          />{:else}<TernIcon name={icon} />{/if}
      </Button>
    {/each}
    {#if busy}<progress
        class="absolute inset-x-0 bottom-0 h-1 w-full accent-primary"
        aria-label={m.s1_file_upload_progress()}
        max="1"
        value={progress}
      ></progress>{/if}
  </div>
{/snippet}
{#if target?.path}<TernFile
    {view}
    {p}
    path={target.path}
    rev=""
    trigger={chip}
  />{:else}{@render chip()}{/if}
