import { onDestroy } from "svelte";
import {
  resetBrowserChrome,
  setBrowserChrome,
} from "../../platform/browser-chrome";

/** Syncs the browser tab title and running indicator for the active session page. */
export function useTerminalBrowserChrome(options: {
  pageActive: () => boolean;
  title: () => string | undefined;
  running: () => boolean;
}) {
  onDestroy(() => {
    if (options.pageActive()) resetBrowserChrome();
  });

  $effect(() => {
    if (!options.pageActive()) return;
    const title = options.title();
    if (title) {
      setBrowserChrome(`${title} · WebMux`, options.running());
    }
  });
}
