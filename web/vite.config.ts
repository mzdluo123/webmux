import { svelte } from "@sveltejs/vite-plugin-svelte";
import { defineConfig, lazyPlugins } from "vite-plus";
import { paraglideVitePlugin } from "@inlang/paraglide-js";
import { sveltekit } from "@sveltejs/kit/vite";
import tailwindcss from "@tailwindcss/vite";
import Icons from "unplugin-icons/vite";
import { FileSystemIconLoader } from "unplugin-icons/loaders";
import { fileURLToPath, URL } from "node:url";

const paraglidePlugins = (() => {
  let cached: ReturnType<typeof paraglideVitePlugin> | undefined;
  return () => {
    cached ??= paraglideVitePlugin({
      project: "./project.inlang",
      outputStructure: "virtual-modules",
    });
    return Array.isArray(cached) ? cached : [cached];
  };
})();

const componentBuild =
  process.env.VITEST || process.argv.some((arg) => arg.includes("storybook"));
export default defineConfig({
  fmt: {
    printWidth: 80,
    tabWidth: 2,
    useTabs: false,
    semi: true,
    trailingComma: "all",
    sortPackageJson: false,
    svelte: true,
    associations: [{ files: ["*.webmanifest"], language: "json" }],
    ignorePatterns: [
      "**/bin/**",
      "**/node_modules/**",
      "**/dist/**",
      "**/.vitest/**",
      "**/.svelte-check/**",
      "**/.svelte-kit/**",
      "**/src/lib/paraglide/**",
      "**/project.inlang/cache/**",
      "**/test-results/**",
      "**/playwright-report/**",
      "**/pnpm-lock.yaml",
      "**/acceptance.local/**",
      "**/storybook-static/**",
    ],
  },
  lint: {
    options: {
      typeAware: true,
      // Svelte-aware type checking remains with svelte-check --tsgo.
      typeCheck: false,
    },
    categories: { correctness: "error" },
    env: { browser: true, node: true },
    rules: {
      "typescript/await-thenable": "off",
      "typescript/no-array-delete": "off",
      "typescript/no-base-to-string": "off",
      "typescript/no-floating-promises": "off",
      "typescript/no-implied-eval": "off",
      "typescript/no-misused-promises": "off",
      "typescript/no-misused-spread": "off",
      "typescript/unbound-method": "off",
    },
    overrides: [
      {
        files: ["**/*.svelte", "**/*.svelte.ts"],
        env: { svelte: true },
      },
      {
        files: ["src/**/*.ts", "src/**/*.svelte.ts"],
        rules: {
          "typescript/await-thenable": "error",
          "typescript/no-array-delete": "error",
          "typescript/no-base-to-string": "error",
          "typescript/no-floating-promises": "error",
          "typescript/no-implied-eval": "error",
          "typescript/no-misused-promises": "error",
          "typescript/no-misused-spread": "error",
          "typescript/unbound-method": "error",
        },
      },
      {
        files: [
          "src/components/code/code-popout.ts",
          "src/hooks/terminal/terminal.svelte.ts",
        ],
        rules: { "typescript/unbound-method": "off" },
      },
    ],
    ignorePatterns: [
      "node_modules/",
      "dist/",
      ".vitest/",
      "src/lib/paraglide/",
      "project.inlang/cache/",
      "test-results/",
      "playwright-report/",
      "storybook-static/",
      ".svelte-kit/",
    ],
  },
  // Iconify icons compile to Svelte components at build time; only imported
  // icons are bundled and nothing is fetched from the Iconify API at runtime.
  plugins: lazyPlugins(() => [
    ...paraglidePlugins(),
    componentBuild ? svelte() : sveltekit(),
    tailwindcss(),
    Icons({
      compiler: "svelte",
      customCollections: {
        lobe: FileSystemIconLoader(
          fileURLToPath(new URL("./src/icons/lobehub", import.meta.url)),
        ),
        os: FileSystemIconLoader(
          fileURLToPath(new URL("./src/icons/os", import.meta.url)),
        ),
      },
    }),
    {
      name: "webmux-chunk-names",
      enforce: "post",
      outputOptions(output) {
        if (
          typeof output.chunkFileNames === "string" &&
          output.chunkFileNames.includes("immutable/chunks/")
        )
          output.chunkFileNames = "_app/immutable/chunks/[name]-[hash].js";
      },
    },
  ]),
  resolve: componentBuild
    ? { alias: { $lib: fileURLToPath(new URL("./src/lib", import.meta.url)) } }
    : undefined,
  worker: {
    plugins: () =>
      paraglidePlugins().filter((plugin) =>
        plugin.name.startsWith("paraglide-virtual-"),
      ),
  },
  build: {
    // Preserve the browser baseline used before the Vite 8 upgrade.
    target: ["chrome107", "edge107", "firefox104", "safari16"],
    rolldownOptions: {
      output: {
        codeSplitting: {
          groups: [
            {
              name: "svelte-vendor",
              test: /[\\/]node_modules[\\/]svelte[\\/]/,
              priority: 30,
            },
            {
              name: "zod-vendor",
              test: /[\\/]node_modules[\\/]zod[\\/]/,
              priority: 25,
            },
            {
              name: "ui-core-vendor",
              test: /[\\/]node_modules[\\/](?:tailwind-variants|@floating-ui|runed|svelte-toolbelt|motion|motion-dom|motion-utils|bits-ui[\\/]dist[\\/]bits[\\/](?:scroll-area|collapsible|dropdown-menu|utilities))[\\/]/,
              priority: 20,
            },
          ],
        },
      },
    },
  },
  // The terminal page is lazy. Without pre-bundling, the dev server discovers
  // xterm on the first terminal visit, re-optimizes and force-reloads the page.
  optimizeDeps: {
    include: [
      "@xterm/xterm",
      "@xterm/addon-fit",
      "@xterm/addon-webgl",
      "@xterm/addon-search",
      "paneforge",
      "@codemirror/language",
      "@codemirror/language-data",
      "@codemirror/lang-javascript",
      "@lezer/highlight",
      "dompurify",
      "marked",
      "beautiful-mermaid",
      "diff",
      "@pierre/diffs",
      "@pierre/diffs/worker",
      "@pierre/diffs/worker/worker.js",
      "pdfjs-dist/legacy/build/pdf.mjs",
    ],
  },
  server: {
    proxy: {
      "/api": "http://127.0.0.1:7681",
      "/ws": { target: "ws://127.0.0.1:7681", ws: true },
    },
  },
});
