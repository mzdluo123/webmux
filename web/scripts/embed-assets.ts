import { createHash } from "node:crypto";
import { readdir, readFile, stat, writeFile } from "node:fs/promises";
import { resolve, join } from "node:path";
import { promisify } from "node:util";
import { brotliCompress, constants } from "node:zlib";
import { zipSync, type Zippable } from "fflate";
import type { Plugin } from "vite";

const brotli = promisify(brotliCompress);
// Matching assets are stored once. The server derives gzip or identity on demand.
const compressible = /\.(html|js|mjs|css|webmanifest|svg|txt|wasm)$/;
const stored = { level: 0, mtime: new Date(1980, 0, 1) } as const;
const buildMetaPattern =
  /<meta\s+name="webmux-build"\s+content="[^"]*"\s*\/?>/i;

function injectBuildMeta(html: string, buildId: string): string {
  const tag = `<meta name="webmux-build" content="${buildId}" />`;
  if (buildMetaPattern.test(html)) {
    return html.replace(buildMetaPattern, tag);
  }
  const headClose = html.indexOf("</head>");
  if (headClose !== -1) {
    return `${html.slice(0, headClose)}    ${tag}\n  ${html.slice(headClose)}`;
  }
  return `${tag}\n${html}`;
}

// Keep the ordinary dist tree usable by preview servers. Go embeds only this
// archive, whose paths retain the existing fs.Sub(Assets, "dist") contract.
export function embedAssets(): Plugin {
  let outDir: string;
  let quality: number;
  return {
    name: "webmux-embed-assets",
    apply: "build",
    configResolved(config) {
      outDir = resolve(config.root, config.build.outDir);
      quality = config.mode === "fast" ? 5 : 11;
    },
    async writeBundle() {
      const files: Zippable = {};
      const names = (await readdir(outDir, { recursive: true })).sort();
      const entries: {
        name: string;
        rel: string;
        path: string;
        data: Buffer;
      }[] = [];
      const digest = createHash("sha256");
      for (const name of names) {
        if (name === "embed.zip" || name.endsWith(".gitkeep")) continue;
        const filePath = join(outDir, name);
        // readdir also lists directories; only regular files are archived.
        if (!(await stat(filePath)).isFile()) continue;
        const rel = name.replaceAll("\\", "/");
        const data = await readFile(filePath);
        digest.update(rel);
        digest.update("\0");
        if (rel === "index.html") {
          digest.update(data.toString("utf8").replace(buildMetaPattern, ""));
        } else {
          digest.update(data);
        }
        digest.update("\0");
        entries.push({ name, rel, path: filePath, data });
      }
      const buildId = digest.digest("hex").slice(0, 16);
      const pending: Promise<void>[] = [];
      for (const item of entries) {
        let data = item.data;
        if (item.rel === "index.html") {
          const stamped = Buffer.from(
            injectBuildMeta(data.toString("utf8"), buildId),
            "utf8",
          );
          if (!stamped.equals(data)) {
            await writeFile(item.path, stamped);
            data = stamped;
          }
        }
        const entry = `dist/${item.rel}`;
        if (compressible.test(item.name) && data.length >= 1024) {
          // zlib runs these on the libuv pool, so assets compress in parallel.
          pending.push(
            (async () => {
              const br = await brotli(data, {
                params: {
                  [constants.BROTLI_PARAM_QUALITY]: quality,
                  [constants.BROTLI_PARAM_SIZE_HINT]: data.length,
                },
              });
              files[`${entry}.br`] = [br, stored];
            })(),
          );
          continue;
        }
        files[entry] = [
          data,
          {
            // WOFF2 and PNG are already compressed. Store them without an
            // additional decompression step on the first font request.
            level: /\.(woff2|png)$/.test(item.name) ? 0 : 9,
            mtime: stored.mtime,
          },
        ];
      }
      await Promise.all(pending);
      // Insertion order varies with compression timing; keep the archive
      // byte-for-byte reproducible.
      const ordered: Zippable = {};
      for (const key of Object.keys(files).sort()) ordered[key] = files[key]!;
      await writeFile(join(outDir, "embed.zip"), zipSync(ordered));
    },
  };
}
