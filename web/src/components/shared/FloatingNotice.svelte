<script lang="ts">
  import { type Snippet } from "svelte";
  import { noticeStack } from "./notice-stack";

  let { children, floating = true }: { children: Snippet; floating?: boolean } =
    $props();
  const stack = noticeStack();

  $effect(() => {
    if (!stack || !floating) return;
    const item = children;
    stack.add(item);
    return () => {
      stack.delete(item);
    };
  });
</script>

{#if !floating || !stack}
  {@render children()}
{/if}
