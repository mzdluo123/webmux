import { afterEach, expect, test, vi } from "vite-plus/test";
import { page, userEvent } from "vite-plus/test/browser";
import { cleanup, render } from "vitest-browser-svelte/pure";
import CodeMarkdownPreview from "./CodeMarkdownPreviewHarness.svelte";
import type {
  ChatCodeLink,
  MarkdownImage,
  MarkdownWorkspace,
} from "../../src/domains/code/markdown-link";

afterEach(async () => {
  await cleanup();
  await userEvent.cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  document.documentElement.classList.remove("dark");
});

const preview = () =>
  document.querySelector<HTMLElement>('[aria-label="Markdown 预览"]')!;
// Every request the page makes; previews must never fetch on their own.
function watchFetch() {
  const requests: string[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn<typeof fetch>(async (input) => {
      requests.push(String(input));
      return new Response("", { status: 404 });
    }),
  );
  return requests;
}
function workspace(
  image: MarkdownWorkspace["image"] = async () => ({
    ok: false,
    reason: "图片不存在",
  }),
) {
  const opened: { path: string; heading?: string }[] = [];
  let reply = "";
  return {
    opened,
    reply: (value: string) => (reply = value),
    value: {
      async open(path: string, heading?: string) {
        opened.push({ path, heading });
        return reply;
      },
      image,
    } satisfies MarkdownWorkspace,
  };
}
async function png(width: number, height: number) {
  const canvas = new OffscreenCanvas(width, height);
  const context = canvas.getContext("2d")!;
  context.fillStyle = "#3c3";
  context.fillRect(0, 0, width, height);
  return canvas.convertToBlob({ type: "image/png" });
}
const filler = (count: number) =>
  Array.from({ length: count }, (_, i) => `段落 ${i + 1}`).join("\n\n");

test.each(["message", "document"] as const)(
  "%s renders standalone and fenced SVG as isolated images with source fallback",
  async (variant) => {
    const svg = [
      '<svg viewBox="0 0 100 40" onload="window.mdScript = true">',
      '<defs><rect id="bar" width="100" height="40"/></defs>',
      "",
      '<use href="#bar" fill="green"/>',
      "</svg>",
    ].join("\n");
    const broken = "<svg><rect></svg>";
    const text = [
      svg,
      "```svg\n" + svg + "\n```",
      "```\n" + broken + "\n```",
    ].join("\n\n");
    render(CodeMarkdownPreview, { variant, text });
    const root = document.querySelector(".markdown-preview")!;
    await expect.poll(() => root.querySelectorAll("img").length).toBe(2);
    for (const image of root.querySelectorAll("img")) {
      expect(image.naturalWidth).toBeGreaterThan(0);
      expect(image.clientWidth).toBeLessThanOrEqual(root.clientWidth);
    }
    expect(root.querySelector("svg[onload], #bar")).toBeNull();
    expect("mdScript" in window).toBe(false);
    await expect.element(page.getByText(broken)).toBeVisible();
  },
);

test("SVG foreground follows the page theme without recoloring explicit fills", async () => {
  const text = [
    '<svg width="3" height="1">',
    '<rect width="1" height="1" fill="var(--fg)"/>',
    '<rect x="1" width="1" height="1" fill="currentColor"/>',
    '<rect x="2" width="1" height="1" fill="black"/>',
    "</svg>",
  ].join("");
  await render(CodeMarkdownPreview, { variant: "message", text });
  const ctx = new OffscreenCanvas(3, 1).getContext("2d")!;
  for (const dark of [false, true]) {
    document.documentElement.classList.toggle("dark", dark);
    await expect
      .poll(async () => {
        const image = document.querySelector<HTMLImageElement>(".markdown-svg");
        if (!image) return;
        await image.decode();
        ctx.drawImage(image, 0, 0);
        const pixels = ctx.getImageData(0, 0, 3, 1).data;
        expect(pixels.slice(0, 4)).toEqual(pixels.slice(4, 8));
        expect(pixels.subarray(8)).toEqual(
          new Uint8ClampedArray([0, 0, 0, 255]),
        );
        return pixels[0] > 128;
      })
      .toBe(dark);
  }
});

test.each(["```svg\n", "```\n", "~~~svg\n", ""])(
  "live SVG %j draws complete children and copies the unfinished path",
  async (fence) => {
    const write = vi
      .spyOn(navigator.clipboard, "writeText")
      .mockResolvedValue();
    const start =
      '<svg viewBox="0 0 100 40" onload="window.mdScript = true">\n<g>';
    const source = start + '\n<text y="16">A &amp; B</text>\n\n<path d="M5 5';
    const view = await render(CodeMarkdownPreview, {
      variant: "message",
      streaming: true,
      text: fence + start,
    });
    const image = page.getByRole("img", { name: "SVG" });
    expect(document.querySelector(".markdown-svg")).toBeNull();
    await view.rerender({ text: fence + source });
    await expect.element(image).toBeVisible();
    const data = () => decodeURIComponent(image.element().getAttribute("src")!);
    expect(data()).toContain("A &amp; B</text></g>");
    expect(data()).not.toContain("<path");
    expect("mdScript" in window).toBe(false);
    await page.getByRole("button", { name: "复制代码" }).click();
    expect(write).toHaveBeenCalledWith(source);
    const next = source + 'h50"/><text>wait &am';
    await view.rerender({ text: fence + next });
    await expect.poll(data).toContain('<path d="M5 5h50"/></g>');
    const end = next + "p; see</text></g></svg>";
    const preview = image.element();
    const closing = fence ? "\n" + fence.slice(0, 3) : "";
    for (let i = 0; i <= closing.length; i++) {
      await view.rerender({ text: fence + end + closing.slice(0, i) });
      expect(image.element()).toBe(preview);
      expect(preview.checkVisibility()).toBe(true);
    }
    await view.rerender({
      text: fence + end + closing,
      streaming: false,
    });
    expect(image.element()).toBe(preview);
    await expect.poll(data).toContain("wait &amp; see</text>");
    expect(preview.parentElement?.textContent).not.toContain(end);
  },
);

test("an incomplete SVG returns to source when the stream or fence ends", async () => {
  const source = '<svg><g><circle r="5"/>';
  const text = "```svg\n" + source;
  const view = await render(CodeMarkdownPreview, {
    variant: "message",
    text,
    streaming: true,
  });
  const image = page.getByRole("img", { name: "SVG" });
  await expect.element(image).toBeVisible();
  await view.rerender({ streaming: false });
  await expect.element(page.getByText(source)).toBeVisible();
  await view.rerender({ streaming: true, text: text + "\n```" });
  await expect.element(page.getByText(source)).toBeVisible();
  expect(document.querySelector(".markdown-svg")).toBeNull();
});

test("scripts, frames, external images, unsafe links and author ids stay inert", async () => {
  const requests = watchFetch();
  const markdown = [
    "# Title",
    "<script>window.mdScript = true</scr" + "ipt>",
    '<iframe src="https://example.com/frame"></iframe>',
    '<img src="https://example.com/a.png" alt="远程">',
    "![外部](https://example.com/b.png)",
    '<a href="javascript:alert(1)">危险</a> <a href="data:text/html,x">数据</a> <a href="file://evil.example/etc/passwd">远端文件</a>',
    '<div id="app">作者</div><a name="top">锚</a>',
    '<span data-md-href="../secret.md" data-md-open="x">伪造</span>',
    "[相对](docs/other.md) [网站](https://example.com) [邮件](mailto:a@example.com)",
    '<img src="docs/a.png" alt="相对图片">',
    '<map name="m"><area href="docs/x.md" shape="default" alt="区域"></map>',
  ].join("\n\n");
  render(CodeMarkdownPreview, { text: markdown, path: "README.md" });
  await expect
    .element(page.getByRole("heading", { name: "Title" }))
    .toBeVisible();
  const root = preview();
  expect(root.querySelector("script, iframe, img, svg, map, area")).toBeNull();
  expect("mdScript" in window).toBe(false);
  expect(root.textContent).toContain("图片：远程（https://example.com/a.png）");
  expect(root.textContent).toContain("图片：外部（https://example.com/b.png）");
  for (const name of ["危险", "数据", "远端文件"]) {
    const link = page.getByText(name).element();
    expect(link.hasAttribute("href")).toBe(false);
    expect(link.hasAttribute("data-md-href")).toBe(false);
  }
  expect(root.querySelector("#app, [name]")).toBeNull();
  expect(document.querySelectorAll("#app").length).toBe(0);
  const forged = page.getByText("伪造").element();
  expect(forged.hasAttribute("data-md-href")).toBe(false);
  expect(forged.hasAttribute("data-md-open")).toBe(false);
  // Relative addresses never reach src/href with their original value.
  for (const element of root.querySelectorAll("[src], [href]"))
    expect(element.getAttribute("src") ?? element.getAttribute("href")).toMatch(
      /^(?:https:|mailto:|blob:)/,
    );
  const site = root.querySelector<HTMLAnchorElement>(
    'a[href="https://example.com"]',
  )!;
  expect(site.target).toBe("_blank");
  expect(site.rel).toBe("noopener noreferrer");
  expect(
    root.querySelector('a[href="mailto:a@example.com"]')?.getAttribute("rel"),
  ).toBe("noopener noreferrer");
  expect(
    page
      .getByText("相对", { exact: true })
      .element()
      .getAttribute("data-md-href"),
  ).toBe("docs/other.md");
  expect(requests.filter((url) => url.includes("example.com"))).toEqual([]);
});

test("chat messages keep images, relative links and headings inert", async () => {
  const requests = watchFetch();
  render(CodeMarkdownPreview, {
    text: '## 标题\n\n![截图](docs/a.png)\n\n[说明](README.md)\n\n<img src="docs/b.png">\n\n<div id="chat-app">作者</div><a name="top">锚</a>',
    variant: "message",
  });
  await expect
    .element(page.getByRole("heading", { name: "标题" }))
    .toBeVisible();
  const heading = page.getByRole("heading", { name: "标题" }).element();
  expect(heading.hasAttribute("id")).toBe(false);
  await expect
    .element(page.getByText("图片：截图（docs/a.png）"))
    .toBeVisible();
  const link = page.getByText("说明").element();
  expect(link.hasAttribute("href")).toBe(false);
  expect(link.hasAttribute("data-md-href")).toBe(false);
  expect(getComputedStyle(link).textDecorationLine).toBe("none");
  expect(
    document.querySelector(
      "img, [data-md-src], [data-md-href], #chat-app, a[name]",
    ),
  ).toBeNull();
  expect(requests).toEqual([]);
});

test("chat messages open code links in the code browser while keeping unsafe links and images inert", async () => {
  const requests = watchFetch();
  const opened: ChatCodeLink[] = [];
  render(CodeMarkdownPreview, {
    text: [
      "## 标题",
      "![截图](docs/a.png)",
      "[绝对路径](file:///repo/web/src/App.svelte#L42-L50) [`sortWorkspaces`](web/src/homeWorktrees.ts:15) [部署说明](docs/deploy.md#systemd)",
      "[外部文档](https://example.com/docs) [危险](javascript:alert(1)) [远端文件](file://evil/etc/passwd) [纯锚点](#section)",
      '<span data-md-href="README.md">伪造</span>',
    ].join("\n\n"),
    variant: "message",
    onopenlink: (target) => opened.push(target),
  });
  const before = location.href;
  await page.getByRole("link", { name: "绝对路径" }).click();
  await page
    .getByRole("link", { name: "sortWorkspaces" })
    .click({ modifiers: ["ControlOrMeta"] });
  (
    page.getByRole("link", { name: "部署说明" }).element() as HTMLElement
  ).focus();
  await userEvent.keyboard("{Enter}");
  expect(opened).toEqual([
    {
      path: "/repo/web/src/App.svelte",
      fromUri: true,
      line: 42,
      endLine: 50,
    },
    {
      path: "web/src/homeWorktrees.ts",
      rawPath: "web/src/homeWorktrees.ts:15",
      line: 15,
    },
    {
      path: "docs/deploy.md",
      heading: "systemd",
    },
  ]);
  expect(location.href).toBe(before);
  const external = page
    .getByRole("link", { name: "外部文档" })
    .element() as HTMLAnchorElement;
  expect(external.getAttribute("href")).toBe("https://example.com/docs");
  expect(external.target).toBe("_blank");
  expect(external.rel).toBe("noopener noreferrer");
  for (const name of ["危险", "远端文件", "纯锚点", "伪造"]) {
    const el = page.getByText(name, { exact: true }).element();
    expect(el.hasAttribute("href"), name).toBe(false);
    expect(el.hasAttribute("data-md-href"), name).toBe(false);
    expect(getComputedStyle(el).textDecorationLine, name).toBe("none");
  }
  expect(document.querySelector("img, [data-md-src]")).toBeNull();
  expect(requests).toEqual([]);
});

test("bare autolinks stop before adjacent CJK text, full-width punctuation and delimiters", async () => {
  watchFetch();
  const sessionUrl = `${location.origin}/s/abcdefgh`;
  const markdown = [
    "- Pull Request: https://github.com/mzdluo123/webmux/pull/888（分支 `feat/multi-host-refinements`）",
    "参考 https://example.com/a、https://example.com/b，或者打开http://127.0.0.1:7681查看。",
    `（https://en.wikipedia.org/wiki/Foo_(bar)）与 https://example.com/c\`code\` 及 ${sessionUrl}（会话）`,
    "[中文维基](https://zh.wikipedia.org/wiki/中文)",
  ].join("\n\n");

  const messageView = await render(CodeMarkdownPreview, {
    text: markdown,
    variant: "message",
  });
  const messageLinks = [
    ...document.querySelectorAll<HTMLAnchorElement>(".markdown-message a"),
  ];
  expect(
    messageLinks.map((a) => ({
      href: a.getAttribute("href"),
      text: a.textContent,
      target: a.getAttribute("target"),
    })),
  ).toEqual([
    {
      href: "https://github.com/mzdluo123/webmux/pull/888",
      text: "https://github.com/mzdluo123/webmux/pull/888",
      target: "_blank",
    },
    {
      href: "https://example.com/a",
      text: "https://example.com/a",
      target: "_blank",
    },
    {
      href: "https://example.com/b",
      text: "https://example.com/b",
      target: "_blank",
    },
    {
      href: "http://127.0.0.1:7681",
      text: "http://127.0.0.1:7681",
      target: "_blank",
    },
    {
      href: "https://en.wikipedia.org/wiki/Foo_(bar)",
      text: "https://en.wikipedia.org/wiki/Foo_(bar)",
      target: "_blank",
    },
    {
      href: "https://example.com/c",
      text: "https://example.com/c",
      target: "_blank",
    },
    {
      href: "/s/abcdefgh",
      text: sessionUrl,
      target: null,
    },
    {
      href: "https://zh.wikipedia.org/wiki/%E4%B8%AD%E6%96%87",
      text: "中文维基",
      target: "_blank",
    },
  ]);
  const codes = [...document.querySelectorAll(".markdown-message code")].map(
    (el) => el.textContent,
  );
  expect(codes).toEqual(["feat/multi-host-refinements", "code"]);
  await messageView.unmount();

  await render(CodeMarkdownPreview, {
    text: "见 https://github.com/mzdluo123/webmux/pull/888（说明）与 [链接](https://example.com/ok)",
    path: "README.md",
  });
  const docLinks = [
    ...preview().querySelectorAll<HTMLAnchorElement>("a[href]"),
  ];
  expect(docLinks.map((a) => a.getAttribute("href"))).toEqual([
    "https://github.com/mzdluo123/webmux/pull/888",
    "https://example.com/ok",
  ]);
});

test("chat code links report unresolvable targets in place", async () => {
  watchFetch();
  const opened: ChatCodeLink[] = [];
  render(CodeMarkdownPreview, {
    text: "[源文件](/repo/cloudbuild.release.yaml) [同步副本](/repo.worktrees/sync/cloudbuild.release.yaml:129)",
    variant: "message",
    onopenlink: (target) => {
      opened.push(target);
      return Promise.resolve(
        target.path.includes(".worktrees") ? "链接目标不在工作区内" : "",
      );
    },
  });
  (
    page.getByRole("link", { name: "同步副本" }).element() as HTMLElement
  ).focus();
  await userEvent.keyboard("{Enter}");
  await expect.element(page.getByText("链接目标不在工作区内")).toBeVisible();
  expect(opened).toEqual([
    {
      path: "/repo.worktrees/sync/cloudbuild.release.yaml",
      rawPath: "/repo.worktrees/sync/cloudbuild.release.yaml:129",
      line: 129,
    },
  ]);
  // A resolvable link on the next activation clears the notice.
  await page.getByRole("link", { name: "源文件" }).click();
  expect(opened.at(-1)).toEqual({ path: "/repo/cloudbuild.release.yaml" });
  await expect
    .poll(() => document.body.textContent)
    .not.toContain("链接目标不在工作区内");
});

test("relative links open workspace paths and report failures in place", async () => {
  watchFetch();
  const space = workspace();
  render(CodeMarkdownPreview, {
    text: [
      "[配置](config.md) [根说明](../../README.md) [示例](./examples/)",
      "[部署](/docs/deploy.md?x=1#systemd) [外部](../../../../etc/passwd)",
      "[本地文件](file:///tmp/plan.md#overview) [缺失](missing.md)",
    ].join("\n\n"),
    path: "docs/guide/intro.md",
    absolutePath: "/repo/docs/guide/intro.md",
    workspace: space.value,
  });
  const before = location.href;
  await page.getByText("配置").click();
  await page.getByText("根说明").click({ modifiers: ["ControlOrMeta"] });
  await page.getByText("示例").click({ modifiers: ["Shift"] });
  await page.getByText("部署").click();
  await page.getByText("外部").click();
  await page.getByText("本地文件").click();
  expect(space.opened).toEqual([
    { path: "docs/guide/config.md", heading: "" },
    { path: "README.md", heading: "" },
    { path: "docs/guide/examples", heading: "" },
    { path: "docs/deploy.md", heading: "systemd" },
    { path: "/etc/passwd", heading: "" },
    { path: "/tmp/plan.md", heading: "overview" },
  ]);
  space.reply("链接目标不存在");
  await page.getByText("缺失").click();
  await expect.element(page.getByText("链接目标不存在")).toBeVisible();
  // Keyboard activation follows the same path.
  space.reply("");
  (page.getByText("配置").element() as HTMLElement).focus();
  await userEvent.keyboard("{Enter}");
  expect(space.opened.at(-1)).toEqual({
    path: "docs/guide/config.md",
    heading: "",
  });
  expect(location.href).toBe(before);
});

test("heading anchors scroll inside the preview without touching the address", async () => {
  watchFetch();
  const text = [
    "[第二个安装](#安装-1) [缺少](#nowhere) [自身](intro.md#用法)",
    "## 安装",
    filler(40),
    "## 安装",
    filler(40),
    "## 用法",
    filler(40),
  ].join("\n\n");
  render(CodeMarkdownPreview, { text, path: "docs/intro.md" });
  const headings = page.getByRole("heading", { name: "安装" });
  await expect.element(headings.first()).toBeVisible();
  expect(headings.elements().map((element) => element.id)).toEqual([
    "md-h-安装",
    "md-h-安装-1",
  ]);
  const before = location.href;
  await page.getByText("第二个安装").click();
  const top = () =>
    headings.elements()[1]!.getBoundingClientRect().top -
    preview().getBoundingClientRect().top;
  await expect.poll(top).toBeLessThan(2);
  expect(top()).toBeGreaterThan(-2);
  expect(location.href).toBe(before);
  await page.getByText("自身").click();
  await expect
    .poll(
      () =>
        page
          .getByRole("heading", { name: "用法" })
          .element()
          .getBoundingClientRect().top - preview().getBoundingClientRect().top,
    )
    .toBeLessThan(2);
  await page.getByText("缺少").click();
  await expect.element(page.getByText("未找到标题“nowhere”")).toBeVisible();
  expect(location.href).toBe(before);
});

test("relative images load as object URLs and failures explain themselves", async () => {
  watchFetch();
  const blob = await png(40, 20);
  const created = vi.spyOn(URL, "createObjectURL");
  const reasons: Record<string, MarkdownImage> = {
    "docs/a.png": { ok: false, reason: "图片不存在" },
    "docs/b.png": { ok: false, reason: "不是可预览的图片" },
    "docs/c.png": { ok: false, reason: "超过 20 MiB 预览上限" },
  };
  const space = workspace(
    async (path) => reasons[path] ?? { ok: true, blob, path },
  );
  render(CodeMarkdownPreview, {
    text: [
      "![首页](img/home.png)",
      '<img src="img/logo.svg" width="80" alt="标志">',
      "![a](a.png) ![b](b.png) ![c](c.png)",
      "![越界](../../x.png)",
      "正文仍然显示",
    ].join("\n\n"),
    path: "docs/README.md",
    workspace: space.value,
  });
  await expect.element(page.getByAltText("首页")).toBeVisible();
  const logo = page.getByAltText("标志").element() as HTMLImageElement;
  expect(logo.getAttribute("width")).toBe("80");
  expect(logo.src).toMatch(/^blob:/);
  expect(created).toHaveBeenCalledTimes(2);
  await expect.element(page.getByText("图片不存在（a.png）")).toBeVisible();
  await expect
    .element(page.getByText("不是可预览的图片（b.png）"))
    .toBeVisible();
  await expect
    .element(page.getByText("超过 20 MiB 预览上限（c.png）"))
    .toBeVisible();
  await expect
    .element(page.getByText("图片不在工作区内（../../x.png）"))
    .toBeVisible();
  await expect.element(page.getByText("正文仍然显示")).toBeVisible();
  await page.getByAltText("首页").click();
  expect(space.opened.at(-1)).toEqual({
    path: "docs/img/home.png",
    heading: undefined,
  });
});

test("busy transfers can be retried", async () => {
  watchFetch();
  const blob = await png(10, 10);
  let busy = true;
  const space = workspace(async (path) =>
    busy
      ? { ok: false, reason: "图片传输繁忙，可重试", retry: true }
      : { ok: true, blob, path },
  );
  render(CodeMarkdownPreview, {
    text: "![图](a.png)",
    path: "README.md",
    workspace: space.value,
  });
  await expect
    .element(page.getByText("图片传输繁忙，可重试（a.png）"))
    .toBeVisible();
  busy = false;
  await page.getByRole("button", { name: "重试加载图片" }).click();
  await expect.element(page.getByAltText("图")).toBeVisible();
});

test("image reads run two at a time, stop at fifty and are cancelled when hidden", async () => {
  watchFetch();
  const blob = await png(4, 4);
  const pending: { resolve: (value: MarkdownImage) => void; path: string }[] =
    [];
  const signals: AbortSignal[] = [];
  let running = 0;
  let peak = 0;
  const space = workspace((path, signal) => {
    signals.push(signal);
    running++;
    peak = Math.max(peak, running);
    const { promise, resolve } = Promise.withResolvers<MarkdownImage>();
    pending.push({
      path,
      resolve: (value) => {
        running--;
        resolve(value);
      },
    });
    return promise;
  });
  const revoked = vi.spyOn(URL, "revokeObjectURL");
  const text = Array.from({ length: 52 }, (_, i) => `![p${i}](p${i}.png)`).join(
    " ",
  );
  const view = await render(CodeMarkdownPreview, {
    text,
    path: "README.md",
    workspace: space.value,
  });
  await expect.poll(() => pending.length).toBe(2);
  pending[0]!.resolve({ ok: true, blob, path: pending[0]!.path });
  pending[1]!.resolve({ ok: true, blob, path: pending[1]!.path });
  await expect.poll(() => pending.length).toBe(4);
  expect(peak).toBe(2);
  await expect.element(page.getByAltText("p0")).toBeVisible();
  expect(preview().textContent).toContain("图片过多，未加载（p50.png）");
  expect(preview().textContent).toContain("图片过多，未加载（p51.png）");
  await view.rerender({ active: false });
  expect(signals.every((signal) => signal.aborted)).toBe(true);
  expect(revoked).toHaveBeenCalledTimes(2);
  expect(preview().querySelector("img")).toBeNull();
  expect(peak).toBe(2);
});

test.each(["message", "document"] as const)(
  "%s fenced code is highlighted by language, unknown languages stay plain",
  async (variant) => {
    watchFetch();
    render(CodeMarkdownPreview, {
      variant,
      text: [
        "```ts",
        'const a: string = "x";',
        "```",
        "```go",
        'func main() { println("x") }',
        "```",
        "```bash",
        'echo "x" && exit 0',
        "```",
        "```nosuchlanguage",
        "plain text",
        "```",
        "```html",
        "<img src=x onerror=alert(1)>",
        "```",
      ].join("\n"),
      path: "README.md",
    });
    const blocks = () => [
      ...document.querySelectorAll(".markdown-preview pre > code"),
    ];
    await expect
      .poll(() => blocks().map((code) => !!code.querySelector("span[class]")))
      .toEqual([true, true, true, false, true]);
    const end = variant === "document" ? "\n" : "";
    expect(blocks()[3]!.children.length).toBe(0);
    expect(blocks()[3]!.textContent).toBe("plain text" + end);
    const html = blocks()[4]!;
    expect(html.querySelector("img")).toBeNull();
    expect(html.textContent).toBe("<img src=x onerror=alert(1)>" + end);
    const keyword = [...blocks()[0]!.querySelectorAll("span")].find(
      (span) => span.textContent === "const",
    )!;
    const light = getComputedStyle(keyword).color;
    document.documentElement.classList.add("dark");
    expect(getComputedStyle(keyword).color).not.toBe(light);
  },
);

test("streaming chat replaces highlighted text and clears stale tokens", async () => {
  const view = await render(CodeMarkdownPreview, {
    variant: "message",
    text: "```ts\nconst a",
  });
  const code = () => document.querySelector(".markdown-message pre code")!;
  await expect.poll(() => code().querySelector("span")).toBeTruthy();
  await view.rerender({ text: "```ts\nconst a = 42;\n```" });
  await expect.poll(() => code().querySelector("span")).toBeTruthy();
  expect(code().textContent).toBe("const a = 42;");
  await view.rerender({ text: "```\nplain\n```" });
  expect(code().textContent).toBe("plain");
  expect(code().children.length).toBe(0);
});

test("captured reading position restores at the same heading, also when mounted hidden", async () => {
  watchFetch();
  const text = Array.from(
    { length: 12 },
    (_, section) =>
      `## Section ${section + 1}\n\n` +
      Array.from(
        { length: 6 },
        (_, paragraph) =>
          `Paragraph ${paragraph + 1} of section ${section + 1}, long enough to wrap across a line or two in the preview.`,
      ).join("\n\n"),
  ).join("\n\n");
  const first = await render(CodeMarkdownPreview, { text });
  const heading = page.getByRole("heading", { name: "Section 7" });
  await expect.element(heading).toBeInTheDocument();
  // Scroll 30 pixels past the seventh heading.
  preview().scrollTop +=
    heading.element().getBoundingClientRect().top -
    preview().getBoundingClientRect().top +
    30;
  const scrollTop = preview().scrollTop;
  const captured = first.component.capture();
  expect(captured.heading).toBe("section-7");
  expect(captured.offset).toBeCloseTo(30, 0);
  await first.unmount();

  const second = await render(CodeMarkdownPreview, {
    text,
    restore: captured,
    hidden: true,
  });
  expect(second.component.capture()).toEqual(captured);
  await second.rerender({ hidden: false });
  await expect.poll(() => preview().scrollTop).toBeCloseTo(scrollTop, 0);
  expect(second.component.capture().heading).toBe("section-7");
  expect(second.component.capture().offset).toBeCloseTo(30, 0);
});

test("streamed flowcharts replace the previous layout and keep the final source", async () => {
  const start = "```mermaid\nflowchart TD\nA --> B";
  const view = await render(CodeMarkdownPreview, {
    variant: "message",
    streaming: true,
    text: start,
  });
  const image = page.getByAltText("Mermaid");
  await expect.element(image).toBeVisible();
  await view.rerender({ text: start + "\nB --> C[更新可见输入框]" });
  await view.rerender({
    text: start + "\nB --> C[更新可见输入框]\n```",
    streaming: false,
  });
  await expect.element(image).toBeVisible();
  expect(
    decodeURIComponent((image.element() as HTMLImageElement).src),
  ).toContain("更新可见输入框");
  expect(document.querySelector("pre")?.textContent).toContain(
    "B --> C[更新可见输入框]",
  );
});

test.each(["message", "document"] as const)(
  "%s renders labelled and unlabelled flowcharts in the browser worker",
  async (variant) => {
    const source = `flowchart TD
    A[点击可见输入框] --> B[TernEditor]
    B --> C[通知 omp 切换焦点]
    B --> D[xterm 隐藏输入框获取焦点]
    D --> E[键盘输入]
    E --> F[PTY → omp]
    F --> G[更新可见输入框]`;
    const view = await render(CodeMarkdownPreview, { variant, text: "" });
    for (const [lang, graph] of [
      ["mermaid", source],
      ["", source],
      ["", "graph LR\nA --> B"],
    ] as const) {
      await view.rerender({ text: `\`\`\`${lang}\n${graph}\n\`\`\`` });
      const image = page.getByAltText("Mermaid");
      await expect.element(image).toBeVisible();
      const svg = decodeURIComponent((image.element() as HTMLImageElement).src);
      expect(svg).toContain(graph === source ? "更新可见输入框" : ">B</text>");
    }
    await view.rerender({ text: `\`\`\`text\n${source}\n\`\`\`` });
    expect(document.querySelector("img")).toBeNull();
    expect(document.querySelector("pre")?.hidden).toBe(false);
  },
);

test.each(["message", "document"] as const)(
  "%s previews Mermaid locally and preserves other code fences",
  async (variant) => {
    const source =
      "sequenceDiagram\n    participant U as 用户\n    U->>B: 打开工作区\n    B-->>U: 完成";
    const fence = (lang: string, code: string) =>
      "```" + lang + "\n" + code + "\n```";
    const text = [
      fence("mermaid", source),
      fence("", source),
      fence("text", source),
      fence("mermaid", "sequenceDiagram\n    participant U"),
      fence("mermaid", "gantt\n  title example"),
    ].join("\n\n");
    render(CodeMarkdownPreview, { variant, text });
    const root = document.querySelector(".markdown-preview")!;
    await expect.poll(() => root.querySelectorAll("img").length).toBe(2);
    for (const img of root.querySelectorAll("img")) {
      expect(img.naturalWidth).toBeGreaterThan(0);
      expect(decodeURIComponent(img.src)).toContain("打开工作区");
      expect(img.src).not.toContain("googleapis");
    }
    expect(root.querySelector(".markdown-mermaid svg")).toBeNull();
    const blocks = root.querySelectorAll("pre");
    expect(blocks[0]?.textContent?.trim()).toBe(source);
    expect([...blocks].map((block) => block.hidden)).toEqual([
      true,
      true,
      false,
      false,
      false,
    ]);
  },
);
