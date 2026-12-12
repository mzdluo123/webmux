<script lang="ts" module>
  import { getContext, setContext, type Snippet } from "svelte";

  const toolbarContext = Symbol();
  type Register = (toolbar: Snippet) => () => void;

  export function getDockToolbar() {
    return getContext<Register | undefined>(toolbarContext);
  }
</script>

<script lang="ts">
  let { register, children }: { register: Register; children: Snippet } =
    $props();
  setContext<Register>(toolbarContext, (toolbar) => register(toolbar));
</script>

{@render children()}
