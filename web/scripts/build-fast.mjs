import { execFileSync } from "node:child_process";
import { hash } from "node:crypto";
import { existsSync, globSync, readFileSync, writeFileSync } from "node:fs";

const stamp = "node_modules/.webmux-build";
const archive = "dist/embed.zip";
const installed = "node_modules/.pnpm/lock.yaml";
const pnpm = (...args) =>
  execFileSync(process.argv[2], args, { stdio: "inherit" });
const digest = (path) => hash("sha256", readFileSync(path));

// Include paths as well as contents so renames and deletions invalidate hits.
function fingerprint(patterns, exclude = []) {
  const paths = globSync(patterns, { exclude, withFileTypes: true })
    .filter((entry) => entry.isFile())
    .map((entry) => `${entry.parentPath}/${entry.name}`)
    .sort();
  return hash("sha256", JSON.stringify(paths.map((p) => [p, digest(p)])));
}

const previous = existsSync(stamp)
  ? readFileSync(stamp, "utf8").split("\n")
  : [];
const dependencies = fingerprint([
  "package.json",
  "pnpm-lock.yaml",
  "pnpm-workspace.yaml",
  "patches/**",
  ".npmrc",
]);
// A separate install (e.g. on another branch) can change the virtual store.
const installKey = () =>
  [
    process.version,
    dependencies,
    existsSync(installed) && digest(installed),
  ].join(":");
if (previous[0] !== installKey() || !existsSync("node_modules/.bin/vp")) {
  pnpm("install", "--frozen-lockfile");
}

// Tailwind also scans markup outside src. Exclude only generated trees.
const inputs = fingerprint(
  ["**/*", ".env*", ".storybook/**"],
  [
    "node_modules/**",
    "dist/**",
    ".svelte-kit/**",
    "src/lib/paraglide/**",
    "project.inlang/cache/**",
    "test-results/**",
    "playwright-report/**",
    "storybook-static/**",
    "*.go",
  ],
);
const key = [installKey(), inputs, process.env.NODE_ENV ?? ""].join("\n");
if (
  existsSync(archive) &&
  previous.join("\n") === `${key}\n${digest(archive)}`
) {
  console.log("Reusing dist/embed.zip");
} else {
  pnpm("exec", "vp", "build", "--mode", "fast");
  writeFileSync(stamp, `${key}\n${digest(archive)}`);
}
