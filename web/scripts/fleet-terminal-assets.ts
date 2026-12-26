import { readFile } from "node:fs/promises";
import { stripTypeScriptTypes } from "node:module";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

// This namespace is intentionally outside dist/. The stock SPA server only
// opens dist; the opt-in coordinator may serve exact entries from this list.
const prefix = "fleet-coordinator/";
const modules = ["path", "transport", "ui"] as const;
function localBrowserImports(source: string): string {
  for (const [packageName, asset] of [
    ["@xterm/xterm", "./xterm.mjs"],
    ["@xterm/addon-fit", "./fit.mjs"],
  ] as const) {
    const imported = `from "${packageName}";`;
    if (source.split(imported).length !== 2) {
      throw new Error(
        `Expected one static coordinator import for ${packageName}`,
      );
    }
    source = source.replace(imported, `from "${asset}";`);
  }
  return source;
}
export async function fleetTerminalAssets(): Promise<
  ReadonlyMap<string, Buffer>
> {
  const entries = new Map<string, Buffer>();
  for (const name of modules) {
    const input = new URL(`./fleet-terminal/${name}.ts`, import.meta.url);
    const raw = await readFile(input, "utf8");
    const source = name === "ui" ? localBrowserImports(raw) : raw;
    entries.set(
      `${prefix}${name}.js`,
      Buffer.from(stripTypeScriptTypes(source, { mode: "strip" }), "utf8"),
    );
  }
  const xterm = dirname(fileURLToPath(import.meta.resolve("@xterm/xterm")));
  const fit = dirname(fileURLToPath(import.meta.resolve("@xterm/addon-fit")));
  for (const [name, path] of [
    ["xterm.mjs", join(xterm, "xterm.mjs")],
    ["fit.mjs", join(fit, "addon-fit.mjs")],
    ["xterm.css", join(xterm, "../css/xterm.css")],
    ["xterm-license.txt", join(xterm, "../LICENSE")],
    ["fit-license.txt", join(fit, "../LICENSE")],
  ] as const)
    entries.set(prefix + name, await readFile(path));
  return entries;
}
