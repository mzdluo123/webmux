import type { Reroute } from "@sveltejs/kit";
import { matchRoute } from "./hooks/shared/route";
import { stripHostPrefix } from "./platform/host-path";

// Preserve the public URL, including remote host and legacy fallback paths.
// Validate raw segments before Kit decodes parameters or trims a trailing slash.
export const reroute: Reroute = ({ url }) =>
  matchRoute(url.pathname).name === "sessions"
    ? "/"
    : stripHostPrefix(url.pathname);
