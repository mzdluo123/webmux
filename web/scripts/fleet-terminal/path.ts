/** The selected deployment prefix comes from the native authenticated shell.
 * Callers pass only literal coordinator endpoints. */
export function fleetPublicPath(basePath: string, route: string): string {
  const segment = /^[A-Za-z0-9_~-][A-Za-z0-9_.~-]*$/;
  const valid = (value: string) =>
    value.startsWith("/") &&
    value
      .slice(1)
      .split("/")
      .every((part) => segment.test(part));
  if ((basePath !== "" && !valid(basePath)) || !valid(route)) {
    throw new Error("invalid coordinator path");
  }
  return basePath + route;
}
