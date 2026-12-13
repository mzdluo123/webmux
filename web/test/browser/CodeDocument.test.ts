import { seedSettings } from "./settings-fixture";
import { beforeEach, afterEach, expect, test, vi } from "vite-plus/test";
import { page, userEvent } from "vite-plus/test/browser";
import { cleanup, render } from "vitest-browser-svelte/pure";
import Harness from "./CodeDocumentHarness.svelte";
import { computeDiff } from "../../src/domains/code/code-diff";

beforeEach(async () => {
  await seedSettings();
});

const shadow = () => document.querySelector("diffs-container")?.shadowRoot;
const code = () => shadow()?.querySelector("pre")?.textContent ?? "";
const scrollbar = () =>
  document.querySelector<HTMLElement>("[data-code-scrollbar]");
const scrollers = () => [
  ...(shadow()?.querySelectorAll<HTMLElement>("[data-code]") ?? []),
];
const gutter = (side: "deletion" | "addition", line: number) =>
  page.elementLocator(
    shadow()!.querySelector(
      `[data-line-type="change-${side}"][data-column-number="${line}"]`,
    )!,
  );
const insertSelection = () =>
  page.getByRole("button", { name: /^插入所选位置/ });
async function chooseCodeMenuItem(name: string) {
  await page.getByRole("button", { name: "代码菜单", exact: true }).click();
  await page.getByRole("menuitem", { name, exact: true }).click();
}
const inserted = () => page.getByLabelText("Inserted reference");

afterEach(async () => {
  await cleanup();
  await userEvent.cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  localStorage.removeItem("webmux.codeDiffStyle");
  localStorage.removeItem("webmux.codeDiffOverflow");
  localStorage.removeItem("webmux.codeLineNumbers");
  localStorage.removeItem("webmux.codeFontSize");
});

test("previews Markdown with isolated SVG and no external images or active HTML", async () => {
  render(Harness, { markdown: true });
  await expect.poll(code, { timeout: 10000 }).toContain("# Project");
  await page.getByRole("button", { name: "预览", exact: true }).click();
  const preview = page.getByLabelText("Markdown 预览");
  await expect
    .element(page.getByRole("heading", { name: "Project" }))
    .toBeVisible();
  await expect.element(preview.getByRole("img", { name: "SVG" })).toBeVisible();
  expect(preview.element().querySelector("script, svg, iframe")).toBeNull();
  const images = preview.element().querySelectorAll("img");
  expect(images).toHaveLength(1);
  expect(images[0]!.src).toMatch(/^data:image\/svg\+xml,/);
  expect(
    performance.getEntriesByName("https://example.com/x.png"),
  ).toHaveLength(0);
  expect(
    (window as unknown as { markdownScript?: boolean }).markdownScript,
  ).toBeUndefined();
  expect(
    (window as unknown as { markdownImage?: boolean }).markdownImage,
  ).toBeUndefined();
  await expect
    .element(page.getByText("图片：diagram（diagram.png）"))
    .toBeVisible();
  const external = preview
    .element()
    .querySelector<HTMLAnchorElement>('a[href="https://example.com"]');
  expect(external?.target).toBe("_blank");
  expect(external?.rel).toContain("noopener");
  expect(preview.element().querySelector('a[href="docs/other.md"]')).toBeNull();
  expect(preview.element().textContent).toContain("relative");
  await page.getByRole("button", { name: "返回源码" }).click();
  await expect.element(page.getByLabelText("只读代码")).toBeVisible();
});

test("unchanged content has no line actions but can insert its file location from the menu", async () => {
  render(Harness, { unchanged: true });
  await expect.element(page.getByText(/文件内容没有变化；/)).toBeVisible();
  await expect
    .element(page.getByRole("button", { name: "文件内查找" }))
    .toBeDisabled();
  const fullFile = page.getByRole("button", { name: "完整文件", exact: true });
  (fullFile.element() as HTMLElement).focus();
  await userEvent.keyboard("{Enter}");
  await expect
    .element(page.getByRole("menuitem", { name: /修改前的文件/ }))
    .toBeVisible();
  await expect
    .element(page.getByRole("menuitem", { name: /修改后的文件/ }))
    .toBeVisible();
  await userEvent.keyboard("{Escape}");
  await expect.element(fullFile).toHaveFocus();
  document.querySelector<HTMLElement>(".code-diff-reader")!.focus();
  await userEvent.keyboard("{Control>}f{/Control}");
  await userEvent.keyboard("{Control>}{Alt>}g{/Alt}{/Control}");
  await userEvent.keyboard("{F3}");
  expect(
    document.querySelector("[data-code-search], [data-code-goto-line]"),
  ).toBeNull();
  await expect.element(insertSelection()).not.toBeInTheDocument();
  await chooseCodeMenuItem("插入文件位置");
  await expect.element(inserted()).toHaveTextContent("/repo/code.txt");
});

test("diff keeps line numbers visible without inheriting obsolete display preferences", async () => {
  localStorage.setItem("webmux.codeLineNumbers", "hide");
  localStorage.setItem("webmux.codeDiffStyle", "split");
  render(Harness);
  await expect.poll(code, { timeout: 10000 }).toContain("changed revision 1");
  expect(shadow()!.querySelector("pre")?.dataset.diffType).toBe("single");
  await expect.element(gutter("addition", 50)).toBeVisible();
  await expect
    .element(page.getByText("点击行号选择；Shift 点击选择范围"))
    .toBeVisible();
  await expect.element(page.getByLabelText("引用来源")).not.toBeInTheDocument();
  await expect.element(insertSelection()).not.toBeInTheDocument();
});

test("expired snapshots retain content and disable mouse and keyboard expansion", async () => {
  render(Harness);
  await expect.poll(code, { timeout: 10000 }).toContain("changed revision 1");
  const expandTop = page.getByRole("button", {
    name: "向下展开 30 行",
    exact: true,
  });
  await expect.element(expandTop).toHaveAttribute("aria-disabled", "false");
  (expandTop.element() as HTMLElement).focus();
  await userEvent.keyboard("{Enter}");
  await expect.poll(code).toContain("ordinary line 20");
  await gutter("addition", 50).click();
  await expect.element(insertSelection()).toBeEnabled();
  await page.getByRole("button", { name: "Expire snapshot" }).click();
  const expandBottom = page.getByRole("button", {
    name: "向上展开 30 行",
    exact: true,
  });
  const foldedBottom = page.getByText("67 行未修改", { exact: true }).first();
  await expect.element(expandBottom).toHaveAttribute("aria-disabled", "true");
  await expect.element(expandBottom).toHaveAttribute("tabindex", "-1");
  await expect.element(foldedBottom).toBeVisible();

  async function expectStillFolded() {
    // A click can scroll the virtualizer even when it cannot expand context.
    // Wait for the render, then assert the range rather than the visible rows.
    for (let frame = 0; frame < 2; frame++) {
      const { promise, resolve } = Promise.withResolvers<number>();
      requestAnimationFrame(resolve);
      await promise;
    }
    await expect.element(foldedBottom).toBeVisible();
  }

  await foldedBottom.click();
  await expectStillFolded();
  const button = expandBottom.element() as HTMLElement;
  button.focus({ preventScroll: true });
  expect(shadow()?.activeElement).toBe(button);
  await userEvent.keyboard("{Enter}");
  await expectStillFolded();
  expect(code()).toContain("changed revision 1");
  await expect.element(insertSelection()).toBeDisabled();
});

test("syntax and inline changes are highlighted in a Worker without interpreting source HTML", async () => {
  render(Harness, { syntax: true });
  await expect
    .poll(code, { timeout: 10000 })
    .toContain("<img src=x onerror=alert(1)>");
  await expect
    .poll(() => shadow()?.querySelectorAll("[data-diff-span]").length ?? 0, {
      timeout: 10000,
    })
    .toBeGreaterThan(0);
  await expect
    .poll(() => shadow()!.querySelectorAll("[data-line] span[style]").length, {
      timeout: 10000,
    })
    .toBeGreaterThan(0);
  expect(shadow()!.querySelector("img, script, [onerror]")).toBeNull();
});

test("real Worker, local context expansion, side-aware references and snapshot replacement", async () => {
  const fetch = vi.spyOn(window, "fetch");
  render(Harness);
  await expect.poll(code, { timeout: 10000 }).toContain("changed revision 1");
  // No selection or layout change should be needed to make initial controls
  // accessible, including when the highlighter has nothing to add.
  await expect
    .element(page.getByRole("button", { name: "向下展开 30 行" }).first())
    .toHaveAttribute("tabindex", "0");
  await gutter("deletion", 50).click();
  await insertSelection().click();
  await expect
    .element(inserted())
    .toHaveTextContent("/repo/code.txt:50（索引版本）");
  await page
    .getByRole("button", { name: "向下展开 30 行", exact: true })
    .first()
    .click();
  await page
    .getByRole("button", { name: "向下展开 30 行", exact: true })
    .first()
    .click();
  const scroller = document.querySelector<HTMLElement>(".code-diff-reader")!;
  scroller.scrollTop = 0;
  await expect.poll(code, { timeout: 10000 }).toContain("ordinary line 1");
  await insertSelection().click();
  await expect
    .element(inserted())
    .toHaveTextContent("/repo/code.txt:50（索引版本）");
  expect(
    fetch.mock.calls.filter(([url]) => String(url).includes("/api/")),
  ).toEqual([]);
  await page.getByRole("button", { name: "Replace snapshot" }).click();
  await expect.poll(code, { timeout: 10000 }).toContain("changed revision 2");
  await expect.element(insertSelection()).not.toBeInTheDocument();
});

test("responsive layout, wrap and line ranges preserve the actual selected source", async () => {
  render(Harness);
  await expect.poll(code, { timeout: 10000 }).toContain("changed revision 1");
  await page.getByRole("button", { name: "Toggle width" }).click();
  await expect
    .poll(() => shadow()?.querySelector("pre")?.dataset.diffType)
    .toBe("split");
  await gutter("addition", 50).click();
  await insertSelection().click();
  await expect.element(inserted()).toHaveTextContent("/repo/code.txt:50");
  await gutter("deletion", 50).click();
  await page.getByRole("button", { name: "Toggle width" }).click();
  await page.getByRole("button", { name: "自动换行", exact: true }).click();
  await expect
    .poll(() => shadow()?.querySelector("pre")?.dataset.overflow)
    .toBe("wrap");
  await insertSelection().click();
  await expect
    .element(inserted())
    .toHaveTextContent("/repo/code.txt:50（索引版本）");
  const oldRow = shadow()!.querySelector(
    '[data-line-type="change-deletion"][data-column-number="50"]',
  )!;
  await page.elementLocator(oldRow).click();
  // Same-side range through unchanged lines in the split view.
  await page.getByRole("button", { name: "Toggle width" }).click();
  await expect
    .poll(() => shadow()?.querySelector("pre")?.dataset.diffType)
    .toBe("split");
  const endSelector = '[data-deletions] [data-column-number="52"]';
  await expect
    .poll(() => Boolean(shadow()?.querySelector(endSelector)), {
      timeout: 10000,
    })
    .toBe(true);
  await page
    .elementLocator(shadow()!.querySelector(endSelector)!)
    .click({ modifiers: ["Shift"] });
  await insertSelection().click();
  await expect
    .element(inserted())
    .toHaveTextContent("/repo/code.txt:50-52（索引版本）");
  await chooseCodeMenuItem("清除行选择");
  await expect.element(insertSelection()).not.toBeInTheDocument();
  await chooseCodeMenuItem("插入文件位置");
  await expect.element(inserted()).toHaveTextContent("/repo/code.txt");
});

test("horizontal scrollbar syncs diff columns and hides in wrap mode", async () => {
  render(Harness, { wide: true });
  await expect.poll(code, { timeout: 10000 }).toContain("changed revision 1");
  await expect
    .poll(() => scrollbar()?.classList.contains("hidden") ?? true)
    .toBe(false);
  scrollbar()!.scrollLeft = 40;
  await expect.poll(() => scrollers()[0]?.scrollLeft ?? 0).toBe(40);
  await page.getByRole("button", { name: "Toggle width" }).click();
  await expect
    .poll(() => shadow()?.querySelector("pre")?.dataset.diffType)
    .toBe("split");
  await expect.poll(() => scrollers().length).toBe(2);
  const positions = () =>
    [scrollbar(), ...scrollers()].map((el) => Math.round(el?.scrollLeft ?? 0));
  scrollbar()!.scrollLeft = 60;
  await expect.poll(positions).toEqual([60, 60, 60]);
  // A direct scrollLeft write can race a queued layout measurement before
  // its scroll event. Exercise the reverse sync with a native wheel gesture.
  await page.elementLocator(scrollers()[1]!).wheel({ delta: { x: -35 } });
  await expect.poll(positions).toEqual([25, 25, 25]);
  await page.getByRole("button", { name: "自动换行", exact: true }).click();
  await expect
    .poll(() => scrollbar()?.classList.contains("hidden") ?? false)
    .toBe(true);
});

test("large deletions stay virtualized, with source-line goto and search", async () => {
  render(Harness, { deleted: true });
  await expect.poll(code, { timeout: 10000 }).toContain("ordinary line 1");
  expect(shadow()!.querySelectorAll("[data-line]").length).toBeLessThan(300);
  await expect.element(insertSelection()).not.toBeInTheDocument();
  await chooseCodeMenuItem("插入文件位置");
  await expect
    .element(inserted())
    .toHaveTextContent("/repo/code.txt（索引版本）");
  await page.getByRole("button", { name: "完整文件", exact: true }).click();
  await expect
    .element(page.getByRole("menuitem", { name: /修改后的文件/ }))
    .not.toBeInTheDocument();
  await userEvent.keyboard("{Escape}");
  document.querySelector<HTMLElement>(".code-diff-reader")!.focus();
  await userEvent.keyboard("{Control>}{Alt>}g{/Alt}{/Control}");
  await page.getByRole("textbox", { name: "跳转到行" }).fill("19800");
  await userEvent.keyboard("{Enter}");
  await expect.poll(code, { timeout: 10000 }).toContain("ordinary line 19800");
  await insertSelection().click();
  await expect
    .element(inserted())
    .toHaveTextContent("/repo/code.txt:19800（索引版本）");
  expect(shadow()!.querySelectorAll("[data-line]").length).toBeLessThan(300);
  await page.getByRole("button", { name: "文件内查找" }).click();
  await page
    .getByRole("textbox", { name: "查找", exact: true })
    .fill("ordinary line 12345 ");
  await page.getByRole("button", { name: "下一个匹配", exact: true }).click();
  await expect.poll(code, { timeout: 10000 }).toContain("ordinary line 12345");
});

test("search can reveal collapsed context and initially searches backwards from the end", async () => {
  render(Harness);
  await expect.poll(code, { timeout: 10000 }).toContain("changed revision 1");
  await page.getByRole("button", { name: "文件内查找" }).click();
  await page
    .getByRole("textbox", { name: "查找", exact: true })
    .fill("ordinary line 1");
  await page.getByRole("button", { name: "上一个匹配", exact: true }).click();
  await expect.poll(code).toContain("ordinary line 120");
  await insertSelection().click();
  await expect.element(inserted()).toHaveTextContent("/repo/code.txt:120");
});

test("replacing or hiding a document cancels its Worker and ignores late results", async () => {
  const NativeWorker = Worker;
  class WorkerStub {
    static instances: WorkerStub[] = [];
    static posts: WorkerStub[] = [];
    data?: { snapshotId: string };
    onmessage?: (event: { data: unknown }) => void;
    terminate = vi.fn();
    constructor(url: URL | string, options?: WorkerOptions) {
      if (!String(url).includes("code-diff.worker"))
        return new NativeWorker(url, options) as unknown as WorkerStub;
      WorkerStub.instances.push(this);
    }
    postMessage(data: { snapshotId: string }) {
      this.data = data;
      WorkerStub.posts.push(this);
    }
    reply(text: string) {
      this.onmessage?.({
        data: {
          snapshotId: this.data!.snapshotId,
          result: computeDiff("", text + "\n"),
        },
      });
    }
  }
  vi.stubGlobal("Worker", WorkerStub);
  render(Harness);
  await expect.poll(() => WorkerStub.posts.length).toBe(1);
  const obsolete = WorkerStub.posts[0];
  await page.getByRole("button", { name: "Replace snapshot" }).click();
  await expect.poll(() => WorkerStub.posts.length).toBe(2);
  expect(obsolete.terminate).toHaveBeenCalledTimes(1);
  WorkerStub.posts[1].reply("new snapshot result");
  await expect.poll(code, { timeout: 10000 }).toContain("new snapshot result");
  obsolete.reply("obsolete snapshot result");
  expect(code()).not.toContain("obsolete snapshot result");
  await page.getByRole("button", { name: "Replace snapshot" }).click();
  await expect.poll(() => WorkerStub.posts.length).toBe(3);
  await page.getByRole("button", { name: "Toggle active" }).click();
  expect(WorkerStub.posts[2].terminate).toHaveBeenCalledTimes(1);
  await page.getByRole("button", { name: "Toggle active" }).click();
  await expect.poll(() => WorkerStub.posts.length).toBe(4);
  WorkerStub.posts[3].reply("resumed snapshot result");
  await expect
    .poll(code, { timeout: 10000 })
    .toContain("resumed snapshot result");
  await page.getByRole("button", { name: "Replace snapshot" }).click();
  await expect.poll(() => WorkerStub.posts.length).toBe(5);
  const limited = WorkerStub.posts[4];
  limited.onmessage?.({
    data: {
      snapshotId: limited.data!.snapshotId,
      result: { kind: "limited", reason: "计算受限" },
    },
  });
  await expect.element(page.getByRole("status")).toHaveTextContent("计算受限");
  expect(document.querySelector('[role="alert"]')).toBeNull();
  await expect
    .element(page.getByRole("button", { name: "完整文件", exact: true }))
    .toBeEnabled();
  const diffViewport = document.querySelector<HTMLElement>(
    "[data-code-diff-viewport]",
  )!;
  await page.getByRole("button", { name: "重试差异计算" }).click();
  expect(diffViewport.contains(document.activeElement)).toBe(true);
  await expect.poll(() => WorkerStub.posts.length).toBe(6);
  WorkerStub.posts[5].onmessage?.({
    data: { snapshotId: "mismatch" },
  });
  await expect
    .element(page.getByRole("alert"))
    .toHaveTextContent("差异结果与当前快照不匹配，请重试");
  await page.getByRole("button", { name: "重试差异计算" }).click();
  expect(diffViewport.contains(document.activeElement)).toBe(true);
  await expect.poll(() => WorkerStub.posts.length).toBe(7);
  WorkerStub.posts[6].reply("retried result");
  await expect.poll(code, { timeout: 10000 }).toContain("retried result");
  expect(diffViewport.contains(document.activeElement)).toBe(true);
  // Idle Worker pooling reused Workers across normal completions rather than spawning 7.
  expect(WorkerStub.instances.length).toBeLessThan(7);
});

test("diff reader supports toolbar zoom panel, Ctrl+wheel and two-finger pinch zoom", async () => {
  render(Harness);
  await expect.poll(code, { timeout: 10000 }).toContain("changed revision 1");
  const host = document.querySelector<HTMLElement>(".code-diff-reader")!;
  expect(host.style.getPropertyValue("--diffs-font-size")).toBe("13px");

  await page.getByRole("button", { name: "缩放" }).click();
  await expect
    .element(page.getByLabelText("当前代码字号"))
    .toHaveTextContent("13px");
  const slider = page.getByRole("slider", { name: "代码字号" });
  (slider.element() as HTMLElement).focus();
  await userEvent.keyboard("{ArrowRight}");
  await expect
    .element(page.getByLabelText("当前代码字号"))
    .toHaveTextContent("14px");
  expect(host.style.getPropertyValue("--diffs-font-size")).toBe("14px");

  const wheelIn = new WheelEvent("wheel", {
    deltaY: -100,
    ctrlKey: true,
    bubbles: true,
    cancelable: true,
  });
  host.dispatchEvent(wheelIn);
  expect(wheelIn.defaultPrevented).toBe(true);
  await expect
    .poll(() => host.style.getPropertyValue("--diffs-font-size"))
    .toBe("16px");

  const touch = (identifier: number, clientX: number, clientY: number) =>
    new Touch({ identifier, target: host, clientX, clientY });
  host.dispatchEvent(
    new TouchEvent("touchstart", {
      touches: [touch(1, 0, 0), touch(2, 160, 0)],
      bubbles: true,
      cancelable: true,
    }),
  );
  host.dispatchEvent(
    new TouchEvent("touchmove", {
      touches: [touch(1, 0, 0), touch(2, 120, 0)],
      bubbles: true,
      cancelable: true,
    }),
  );
  await expect
    .poll(() => host.style.getPropertyValue("--diffs-font-size"))
    .toBe("12px");
  host.dispatchEvent(
    new TouchEvent("touchend", {
      touches: [],
      bubbles: true,
      cancelable: true,
    }),
  );

  await page.getByRole("button", { name: "重置" }).click();
  await expect
    .poll(() => host.style.getPropertyValue("--diffs-font-size"))
    .toBe("13px");
});
