// Observe only the shell's page roots. Terminal output and chat updates inside
// a cached page must not schedule work. A loading or error page also counts as
// visible, so it keeps ownership while the session module is loading.
export function watchSessionPages(root: HTMLElement, recover: () => void) {
  let frame = 0;
  let attempted = false;
  function check() {
    frame = 0;
    if (document.hidden || !root.isConnected) return;
    const pages = Array.from(root.children);
    if (
      !pages.length ||
      pages.some((page) => page.getAttribute("data-cache-hidden") !== "true")
    ) {
      attempted = false;
      return;
    }
    if (attempted) return;
    attempted = true;
    recover();
  }
  function schedule() {
    if (!frame) frame = requestAnimationFrame(check);
  }
  const observer = new MutationObserver((changes) => {
    if (changes.some((change) => change.type === "childList")) observePages();
    schedule();
  });
  function observePages() {
    observer.disconnect();
    observer.observe(root, { childList: true });
    for (const page of root.children) {
      observer.observe(page, { attributeFilter: ["data-cache-hidden"] });
    }
  }
  observePages();
  schedule();
  window.addEventListener("pageshow", schedule);
  document.addEventListener("visibilitychange", schedule);
  return () => {
    cancelAnimationFrame(frame);
    observer.disconnect();
    window.removeEventListener("pageshow", schedule);
    document.removeEventListener("visibilitychange", schedule);
  };
}
