<script lang="ts" module>
  import { getContext, setContext, type Snippet } from "svelte";

  const toolbarContext = Symbol();
  export type DockTools = { header?: Snippet; modes: Snippet };
  type Toolbar = {
    readonly current?: DockTools;
    register: (tools: DockTools) => () => void;
  };

  export function getDockToolbar() {
    return getContext<Toolbar | undefined>(toolbarContext);
  }
</script>

<script lang="ts">
  let {
    register,
    children,
  }: { register?: Toolbar["register"]; children: Snippet } = $props();
  let current = $state.raw<DockTools>();
  setContext<Toolbar>(toolbarContext, {
    get current() {
      return current;
    },
    register(tools) {
      if (register) return register(tools);
      current = tools;
      return () => {
        if (current === tools) current = undefined;
      };
    },
  });
</script>

{@render children()}
