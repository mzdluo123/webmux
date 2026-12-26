import { appPathname, publicPath } from "./platform/web-base";
import type { Reroute } from "@sveltejs/kit";
import { matchRoute } from "./hooks/shared/route";
import { stripHostPrefix } from "./platform/host-path";

// Preserve the public URL, including remote host and legacy fallback paths.
// Validate raw segments before Kit decodes parameters or trims a trailing slash.
export const reroute: Reroute = ({ url }) => {
  const path = appPathname(url.pathname);
  return publicPath(
    matchRoute(path).name === "sessions" ? "/" : stripHostPrefix(path),
  );
};
