import { vitePreprocess } from "@sveltejs/vite-plugin-svelte";
import adapter from "@sveltejs/adapter-static";
import { access, rename } from "node:fs/promises";
import { join } from "node:path";

const pages = process.env.WEBMUX_BUILD_DIR || "dist";
const site = adapter({ pages, fallback: "200.html" });
export default {
  preprocess: vitePreprocess(),
  kit: {
    // Kit builds client and fallback in separate config loads. WebMux checks
    // updates via the content digest stamped into the final embedded entry.
    version: { name: "webmux" },
    files: { assets: "public" },
    // The static entry is mounted at runtime; keep immutable module/CSS URLs relative to each asset.
    paths: { relative: true },
    adapter: {
      ...site,
      async adapt(builder) {
        await site.adapt(builder);
        const entry = join(pages, "index.html");
        if (
          await access(entry).then(
            () => true,
            () => false,
          )
        )
          throw new Error("Static index conflicts with SPA fallback");
        await rename(join(pages, "200.html"), entry);
        const { embedAssets } = await import("./scripts/embed-assets.ts");
        await embedAssets(pages, process.argv.includes("fast") ? 5 : 11);
      },
    },
  },
};
