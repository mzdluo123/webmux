import { publicPath } from "./web-base";

interface Navigation {
  go(path: string, replace: boolean): void;
  update(path: string | URL): void;
}
let router: Navigation | undefined;
export function installNavigation(value: Navigation) {
  router = value;
  return () => {
    if (router === value) router = undefined;
  };
}

export function visit(path: string, replace = false) {
  path = publicPath(path);
  if (router) router.go(path, replace);
  else if (replace) location.replace(path);
  else location.assign(path);
}

/** Fragment cleanup also runs during startup, before the router is mounted. */
export function updateAddress(path: string | URL) {
  if (typeof path === "string") path = publicPath(path);
  if (router) router.update(path);
  else history.replaceState(history.state, "", path);
}
