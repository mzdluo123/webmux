<script lang="ts">
  import type { Snippet } from "svelte";
  import { m } from "$lib/paraglide/messages.js";
  import {
    label,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import { mediaTarget, imageBlob } from "../../domains/terminal/tern-media";
  import type { TernView } from "./tern-view";
  import TernWeb from "./TernWeb.svelte";
  import TernImage from "./TernImage.svelte";
  import TernFile from "./TernFile.svelte";
  import TernAttachment from "./TernAttachment.svelte";

  let {
    node,
    view,
    tree,
  }: { node: TernNode; view: TernView; tree: Snippet<[TernNode]> } = $props();
  const p = $derived(node.props);
  const address = $derived(
    label(
      node.kind === "web"
        ? p.url
        : node.kind === "media"
          ? p.path
          : p.href || p.path,
    ),
  );
  const target = $derived(
    mediaTarget(address, location.origin, node.kind !== "web"),
  );
  const rev = $derived(label(p.rev));
  const src = $derived(
    p.builtin === "omp" ? undefined : imageBlob(view.blobs.get(label(p.blob))),
  );
</script>

{#if node.kind === "image"}
  {#key src}<TernImage {node} {view} {tree} {src} {target} />{/key}
{:else}
  <!-- A changed address, revision or session always requires a fresh opt-in. -->
  {#key JSON.stringify([view.sessionId, address, rev])}
    {#if node.kind === "attachment"}
      <TernAttachment {node} {view} {target} {src} />
    {:else if target?.path}
      <TernFile {view} {p} path={target.path} {rev} web={node.kind === "web"} />
    {:else if node.kind === "web" && target?.href}
      <TernWeb
        {view}
        {p}
        href={target.href}
        title={label(p.title) || new URL(target.href).hostname}
      />
    {:else}
      <span class="text-xs wrap-anywhere text-muted-foreground"
        >{label(p.title) || address} · {m.s4_tern_no_preview()}</span
      >
    {/if}
  {/key}
{/if}
