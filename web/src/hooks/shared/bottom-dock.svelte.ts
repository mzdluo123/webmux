// Chat, soft keys and resizable drafts can all occupy the bottom edge. Only
// measure while a floating layer is visible, including after a pane switch.
export function useBottomDockLift(
  enabled: () => boolean,
  selector = "[data-bottom-dock]",
) {
  let lift = $state(0);
  $effect(() => {
    if (!enabled()) return;
    function measure() {
      let top = window.innerHeight;
      for (const dock of document.querySelectorAll(selector)) {
        const rect = dock.getBoundingClientRect();
        if (rect.height > 0 && rect.bottom > 0) top = Math.min(top, rect.top);
      }
      lift = Math.max(0, window.innerHeight - top);
    }
    measure();
    const timer = setInterval(measure, 400);
    window.addEventListener("resize", measure);
    return () => {
      clearInterval(timer);
      window.removeEventListener("resize", measure);
    };
  });
  return () => lift;
}
