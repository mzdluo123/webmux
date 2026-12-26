<script lang="ts">
  import { onDestroy, type Snippet } from "svelte";
  import { m } from "$lib/paraglide/messages.js";
  import { ListButton } from "$lib/components/ui/list-button";
  import { Button } from "$lib/components/ui/button";
  import { ResponsiveDialog } from "$lib/components/ui/responsive-dialog";
  import * as DropdownMenu from "$lib/components/ui/dropdown-menu";
  import Photo from "~icons/tabler/photo";
  import Pen from "~icons/tabler/pencil";
  import Next from "~icons/tabler/chevron-right";
  import Prev from "~icons/tabler/chevron-left";
  import Dots from "~icons/tabler/dots";
  import {
    imageBlob,
    mediaBound,
    type mediaTarget,
  } from "../../domains/terminal/tern-media";
  import {
    label,
    fields,
    type TernNode,
  } from "../../hooks/terminal/tern-document.svelte";
  import { copyText } from "../../platform/clipboard";
  import { gesture, type TernView } from "./tern-view";
  import TernPicture from "./TernPicture.svelte";
  import TernAnnotator from "./TernAnnotator.svelte";
  import TernFile from "./TernFile.svelte";
  import { launchConfigIcon } from "../../domains/settings/launch-configs";
  import LaunchConfigIcon from "../settings/LaunchConfigIcon.svelte";
  let {
    node,
    view,
    tree,
    src,
    target,
  }: {
    node: TernNode;
    view: TernView;
    tree: Snippet<[TernNode]>;
    src?: string;
    target: ReturnType<typeof mediaTarget>;
  } = $props();
  const p = $derived(node.props);
  const max = $derived(fields(p.max));
  const alt = $derived(
    label(p.alt || p.title || p.aria) || m.s5_subject_image(),
  );
  const actions = $derived(fields(p.actions));
  const click = $derived(label(actions.click) || "zoom");
  const double = $derived(label(actions.dblclick));
  const menu = $derived.by(() => {
    const items = Array.isArray(actions.menu) ? actions.menu : actions.hold;
    if (!Array.isArray(items)) return [];
    return items
      .map((item) => fields(typeof item === "string" ? { id: item } : item))
      .filter((item) => !item.hidden);
  });
  const gallery = $derived.by(() => {
    if (!selected) return [];
    return (node.parent?.children ?? [node]).filter(
      (child) =>
        child.kind === "image" &&
        !child.props.hidden &&
        !child.props.builtin &&
        imageBlob(view.blobs.get(label(child.props.blob))),
    );
  });
  let selected = $state<TernNode>();
  const index = $derived(selected ? gallery.indexOf(selected) : -1);
  let image = $state<HTMLImageElement>();
  let loaded = $state(false);
  let failed = $state(false);
  let annotate = $state(false);
  let openMenu = $state(false);
  let openFile = $state(false);
  let timer: ReturnType<typeof setTimeout> | undefined;
  onDestroy(() => clearTimeout(timer));
  function act(action: string, source: "click" | "double" | "menu") {
    if (p.disabled) return;
    if (action === "annotate" && view.writable) {
      if (loaded) annotate = true;
      else view.send(node, { ev: "action", act: action });
    } else if (action === "zoom" || action === "annotate") {
      if (loaded) selected = node;
    } else if (action === "open") {
      if (target?.href)
        window.open(target.href, "_blank", "noopener,noreferrer");
      else if (target?.path) openFile = true;
    } else if (action === "copy") void copyText(label(p.href) || alt);
    else if (source === "menu") {
      const split = action.indexOf("=");
      if (view.writable)
        view.send(node, {
          ev: "action",
          act: split < 0 ? action : action.slice(0, split),
          ...(split < 0 ? {} : { value: action.slice(split + 1) }),
        });
    } else gesture(view, node, source === "double");
  }
  function press(event: MouseEvent) {
    if ((event.metaKey || event.ctrlKey) && target) return act("open", "click");
    if (!double || event.detail === 0) return act(click, "click");
    clearTimeout(timer);
    if (event.detail === 1) timer = setTimeout(() => act(click, "click"), 260);
  }
  function decoded(event: Event) {
    if (!(event.currentTarget instanceof HTMLImageElement)) return;
    const { naturalWidth: w, naturalHeight: h } = event.currentTarget;
    if (!w || !h || Math.max(w, h) > 4096) failed = true;
    else loaded = true;
  }
  const width = $derived(typeof p.w === "number" && p.w > 0 ? p.w : undefined);
  const height = $derived(typeof p.h === "number" && p.h > 0 ? p.h : undefined);
</script>

<div
  class="relative min-w-0 max-w-(--image-width)"
  style:--image-width={mediaBound(max.w, true) ?? "100%"}
  style:--image-height={mediaBound(max.h) ?? "none"}
>
  {#if typeof p.builtin === "string" && p.builtin}
    <span
      role="img"
      aria-label={label(p.alt) || p.builtin}
      class="inline-flex text-primary"
      ><LaunchConfigIcon icon={launchConfigIcon({ cmd: [p.builtin] })} /></span
    >
  {:else}
    <ListButton
      variant="content"
      class="relative block max-w-full"
      title={label(p.title) || alt}
      aria-label={label(p.aria) || alt}
      disabled={!!p.disabled || (!loaded && !actions.click)}
      onclick={press}
      ondblclick={() => {
        if (double) {
          clearTimeout(timer);
          act(double, "double");
        }
      }}
      oncontextmenu={(event) => {
        if (menu.length) {
          event.preventDefault();
          openMenu = true;
        }
      }}
    >
      {#if src && !failed}
        <img
          bind:this={image}
          class={[
            "max-h-(--image-height) max-w-full rounded-md object-contain hover:opacity-85",
            !loaded && "absolute invisible",
            click === "zoom" ? "cursor-zoom-in" : "cursor-pointer",
          ]}
          {src}
          {alt}
          {width}
          {height}
          onload={decoded}
          onerror={() => (failed = true)}
        />
        {#if click === "annotate" && view.writable && loaded}<span
            class="absolute right-1 bottom-1 rounded-sm bg-background p-1"
            ><Pen aria-hidden="true" class="size-4" /></span
          >{/if}
      {/if}
      {#if !loaded}
        <span
          class="flex min-h-10 items-center gap-2 rounded-md border border-dashed px-2 text-xs wrap-anywhere text-muted-foreground"
          aria-busy={!failed}
          title={failed ? m.s5_image_decode_failed() : m.s5_loading_image()}
          ><Photo class="size-4 shrink-0" aria-hidden="true" />{alt}</span
        >
      {/if}
    </ListButton>
  {/if}
  {#if node.children.length}<div
      class="pointer-events-none absolute inset-0 flex flex-col"
    >
      {#each node.children as child (child)}<div class="pointer-events-auto">
          {@render tree(child)}
        </div>{/each}
    </div>{/if}
  {#if menu.length}
    <div class="absolute top-1 right-1">
      <DropdownMenu.Root bind:open={openMenu}>
        <DropdownMenu.Trigger>
          {#snippet child({ props })}<Button
              {...props}
              size="icon-touch-sm"
              variant="outline"
              title={m.s4_more_actions()}
              aria-label={m.s4_more_actions()}
              ><Dots aria-hidden="true" /></Button
            >{/snippet}
        </DropdownMenu.Trigger>
        <DropdownMenu.Content align="end">
          {#each menu as item, i (i)}
            {@const id = label(item.id)}
            {#if id === "-"}<DropdownMenu.Separator />
            {:else if item.header}<DropdownMenu.Label
                >{label(item.header)}</DropdownMenu.Label
              >
            {:else if id}<DropdownMenu.Item
                disabled={!!item.disabled}
                variant={item.danger ? "destructive" : "default"}
                onSelect={() => act(id, "menu")}
                >{label(item.label) || id}</DropdownMenu.Item
              >{/if}
          {/each}
        </DropdownMenu.Content>
      </DropdownMenu.Root>
    </div>
  {/if}
</div>
{#if selected && index >= 0}
  {@const current = selected.props}
  {@const name = label(current.alt || current.title) || m.s5_subject_image()}
  {@const picture = imageBlob(view.blobs.get(label(current.blob)))}
  <ResponsiveDialog
    title={name}
    description={gallery.length > 1
      ? `${index + 1} / ${gallery.length}`
      : m.s5_image_preview()}
    onclose={() => (selected = undefined)}
    drawerFullScreen
    class="sm:max-w-5xl"
  >
    {#snippet actions()}
      {#if gallery.length > 1}
        <div class="flex">
          <Button
            variant="ghost"
            size="icon-touch"
            title={m.s3_reader_prev_item()}
            aria-label={m.s3_reader_prev_item()}
            disabled={!index}
            onclick={() => (selected = gallery[index - 1])}
            ><Prev aria-hidden="true" /></Button
          >
          <Button
            variant="ghost"
            size="icon-touch"
            title={m.s3_reader_next_item()}
            aria-label={m.s3_reader_next_item()}
            disabled={index === gallery.length - 1}
            onclick={() => (selected = gallery[index + 1])}
            ><Next aria-hidden="true" /></Button
          >
        </div>
      {/if}
    {/snippet}
    <div class="h-[65dvh]">
      {#if picture}{#key picture}<TernPicture
            src={picture}
            alt={name}
            {view}
          />{/key}{/if}
    </div>
    {#if selected === node && target?.href}<Button
        href={target.href}
        variant="link"
        target="_blank"
        rel="noopener noreferrer">{m.s1_kbd_open()}</Button
      >{/if}
  </ResponsiveDialog>
{/if}
{#if annotate && image}<TernAnnotator
    {view}
    {node}
    {image}
    close={() => (annotate = false)}
  />{/if}
{#if openFile && target?.path}{#key target.path}<TernFile
      {view}
      {p}
      path={target.path}
      rev=""
    />{/key}{/if}
