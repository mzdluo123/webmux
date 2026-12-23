<script lang="ts">
  import { onDestroy, type Snippet } from "svelte";
  import { Button } from "$lib/components/ui/button";
  import { ResponsiveDialog } from "$lib/components/ui/responsive-dialog";
  import { m } from "$lib/paraglide/messages.js";
  import {
    fields,
    label,
    type Props,
  } from "../../hooks/terminal/tern-document.svelte";
  import {
    mediaReader,
    mediaType,
  } from "../../domains/terminal/tern-media-file";
  import { mediaBound } from "../../domains/terminal/tern-media";
  import { basename, formatBytes } from "../../domains/code/code-image";
  import type { TernView } from "./tern-view";
  import CodeHtmlPreview from "../code/CodeHtmlPreview.svelte";
  import TernPicture from "./TernPicture.svelte";
  import X from "~icons/tabler/x";
  import Download from "~icons/tabler/download";

  let {
    path,
    rev,
    view,
    p,
    web = false,
    trigger,
  }: {
    path: string;
    rev: string;
    view: TernView;
    p: Props;
    web?: boolean;
    trigger?: Snippet<[() => void]>;
  } = $props();
  const name = $derived(rev ? `${path} · ${rev}` : path);
  const max = $derived(fields(p.max));
  let expanded = $state(false);
  let failed = $state(false);
  let opened = $state(false);
  let source = $state("");
  let kind = $state("");
  let blob = $state.raw<Blob>();
  let html = $state("");
  let model = $state.raw<(typeof import("./TernModel.svelte"))["default"]>();
  let pdf =
    $state.raw<(typeof import("../code/CodePdfView.svelte"))["default"]>();
  let controller: AbortController | undefined;
  let read = $state.raw<(path: string) => Promise<Blob>>();
  function close() {
    controller?.abort();
    if (source.startsWith("blob:")) URL.revokeObjectURL(source);
    source = kind = html = "";
    blob = undefined;
    opened = failed = expanded = false;
  }
  onDestroy(close);
  async function load() {
    if (opened || !view.sessionId) return;
    opened = true;
    controller = new AbortController();
    const { signal } = controller;
    try {
      const scoped = await mediaReader(view.sessionId, rev, signal);
      const file = await scoped(path);
      const type = web ? "text/html" : await mediaType(file, path);
      signal.throwIfAborted();
      if (web) {
        const text = await file.text();
        signal.throwIfAborted();
        html = text;
      } else if (type === "image/svg+xml") {
        // Opening an SVG blob URL in a tab would give scripts the app's origin.
        // A data URL keeps it opaque even outside the passive <img> context.
        const reader = new FileReader();
        const url = await new Promise<string>((resolve, reject) => {
          reader.onload = () => resolve(String(reader.result));
          reader.onerror = () => reject(reader.error);
          reader.readAsDataURL(file.slice(0, file.size, type));
        });
        signal.throwIfAborted();
        source = url;
      } else if (type === "model") {
        const module = await import("./TernModel.svelte");
        signal.throwIfAborted();
        model = module.default;
      } else if (type === "application/pdf") {
        const module = await import("../code/CodePdfView.svelte");
        signal.throwIfAborted();
        pdf = module.default;
      } else {
        // The address stays in passive media elements or a download, never
        // in a same-origin frame/window (including for SVG and HTML files).
        const passive = /^(image|video|audio)\//.test(type);
        source = URL.createObjectURL(
          file.slice(0, file.size, passive ? type : "application/octet-stream"),
        );
      }
      read = scoped;
      blob = file;
      kind = type;
    } catch {
      if (!signal.aborted) {
        failed = true;
        controller?.abort();
      }
    }
  }
</script>

{#if trigger}{@render trigger(load)}{/if}
{#if opened || !trigger}
  <div
    class="flex min-w-0 flex-col gap-1 max-w-(--file-width)"
    style:--file-width={mediaBound(max.w, true) ?? "100%"}
  >
    <div class="flex items-center gap-1 text-xs">
      <span class="min-w-0 flex-1 wrap-anywhere" title={name}>{name}</span>
      {#if blob}<span class="text-muted-foreground"
          >{formatBytes(blob.size)}</span
        >{/if}
      {#if source}<Button
          href={source}
          download={basename(path)}
          variant="ghost"
          size="icon-touch-sm"
          aria-label={m.s5_action_download()}
          title={m.s5_action_download()}><Download aria-hidden="true" /></Button
        >{/if}
      {#if opened}<Button
          variant="ghost"
          size="icon-touch-sm"
          title={m.s1_close()}
          aria-label={m.s1_close()}
          onclick={close}><X aria-hidden="true" /></Button
        >
      {:else if view.sessionId}<Button
          variant="outline"
          size="sm"
          onclick={load}>{m.s5_preview()}</Button
        >
      {:else}<span>{m.s4_tern_no_preview()}</span>{/if}
    </div>
    {#if failed}<p role="alert" class="text-xs text-destructive">
        {m.s1_page_load_failed({ label: name })}
      </p>
    {:else if blob}
      {@const file = blob}
      <div
        class="flex h-[20lh] max-h-(--file-height) min-h-0 flex-col justify-center overflow-hidden rounded-md border"
        style:--file-height={mediaBound(max.h) ?? "60vh"}
      >
        {#if web}<CodeHtmlPreview text={html} />
        {:else if kind.startsWith("image/")}<TernPicture
            src={source}
            alt={name}
            {view}
            link={label(p.link)}
            expand={() => (expanded = true)}
          />
        {:else if kind.startsWith("video/")}<video
            controls
            playsinline
            class="size-full"
            src={source}
            aria-label={name}
            onerror={() => (failed = true)}><track kind="captions" /></video
          >
        {:else if kind.startsWith("audio/")}<audio
            controls
            class="w-full"
            src={source}
            aria-label={name}
            onerror={() => (failed = true)}
          ></audio>
        {:else if kind === "application/pdf" && pdf}
          {@const Pdf = pdf}
          <Pdf
            document={{ path, size: file.size, downloadable: false }}
            source={() => Promise.resolve(file)}
          />
        {:else if kind === "model" && model}
          {@const Model = model}
          {#if read}<Model {path} {read} blob={file} />{/if}
        {:else}<p class="text-center text-xs text-muted-foreground">
            {m.s5_no_preview_download_raw()}
          </p>{/if}
      </div>
    {:else if opened}<span role="status">{m.s5_loading()}</span>{/if}
  </div>
{/if}
{#if expanded}
  <ResponsiveDialog
    title={name}
    description={m.s5_image_preview()}
    onclose={() => (expanded = false)}
    class="sm:max-w-5xl"
    drawerFullScreen
    ><div class="h-[65dvh]">
      <TernPicture src={source} alt={name} {view} />
    </div></ResponsiveDialog
  >
{/if}
