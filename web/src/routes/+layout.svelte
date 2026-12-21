<script lang="ts">
  import { afterNavigate, goto, replaceState } from "$app/navigation";
  import { page } from "$app/state";
  import { onDestroy, type Snippet } from "svelte";
  import { initializeLocale } from "$lib/locale";
  import App from "../App.svelte";
  import RenderBoundary from "../components/shared/RenderBoundary.svelte";
  import { initializeTheme } from "../hooks/settings/theme";
  import { watchFrontendBuild } from "../platform/build-version";
  import { trackInstallation } from "../platform/install.svelte";
  import { installNavigation } from "../platform/navigation";
  import "../styles.css";

  let { children }: { children: Snippet } = $props();
  initializeLocale();
  initializeTheme();
  trackInstallation();
  watchFrontendBuild();
  let started = false;
  const go = (path: string, replace: boolean) => {
    void goto(path, { replaceState: replace, keepFocus: true, noScroll: true });
  };
  onDestroy(
    installNavigation({
      go,
      update(path) {
        if (started) replaceState(path, page.state);
        else history.replaceState(history.state, "", path);
      },
    }),
  );
  afterNavigate(({ from }) => {
    started = true;
    if (from) window.dispatchEvent(new Event("webmux:navigated"));
  });
  function restore(event: PageTransitionEvent) {
    if (event.persisted && page.url.href !== location.href)
      go(location.href, true);
  }
</script>

<svelte:window onpageshow={restore} />
<RenderBoundary>
  <App {children} committedTarget={() => page.data.target} />
</RenderBoundary>
