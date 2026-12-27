<script lang="ts">
  import IconLoader2 from "~icons/tabler/loader-2";
  import IconTerminal2 from "~icons/tabler/terminal-2";
  import {
    Button,
    type ButtonSize,
    type ButtonVariant,
  } from "$lib/components/ui/button";

  // Starts a login shell in one click. While one starts, the button keeps
  // its focus and ignores further clicks.
  let {
    label,
    hint = label,
    shortcut,
    variant,
    size,
    busy = false,
    disabled = false,
    onclick,
  }: {
    label: string;
    /** The tooltip: the target, or why nothing can be opened. */
    hint?: string;
    /** For `aria-keyshortcuts`. */
    shortcut?: string;
    variant: ButtonVariant;
    size: ButtonSize;
    busy?: boolean;
    disabled?: boolean;
    onclick: () => void;
  } = $props();
</script>

<!-- A disabled button ignores the pointer; the wrapper still shows why. -->
<span class="inline-flex shrink-0" title={hint}>
  <Button
    {variant}
    {size}
    {disabled}
    aria-label={label}
    aria-keyshortcuts={shortcut}
    aria-busy={busy}
    title={hint}
    {onclick}
  >
    {#if busy}<IconLoader2
        class="animate-spin motion-reduce:animate-none"
        aria-hidden="true"
      />{:else}<IconTerminal2 aria-hidden="true" />{/if}
  </Button>
</span>
