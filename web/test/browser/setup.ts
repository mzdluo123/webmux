import "../../src/styles.css";
import { installNavigation } from "../../src/platform/navigation";
installNavigation({
  go(path, replace) {
    if (replace) history.replaceState(history.state, "", path);
    else history.pushState(null, "", path);
    window.dispatchEvent(new PopStateEvent("popstate"));
  },
  update(path) {
    history.replaceState(history.state, "", path);
  },
});
window.addEventListener("popstate", () =>
  window.dispatchEvent(new Event("webmux:navigated")),
);
