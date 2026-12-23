import { afterEach, expect, test, vi } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { cleanup, render } from "vitest-browser-svelte/pure";
import Harness from "./WorkspaceFeedbackHarness.svelte";

const initialSize = document.documentElement.style.fontSize;
afterEach(async () => {
  document.documentElement.style.fontSize = initialSize;
  vi.restoreAllMocks();
  await cleanup();
  await page.viewport(1024, 900);
});

test("a failed render keeps navigation usable and retries without exposing the error", async () => {
  const log = vi.spyOn(console, "error").mockImplementation(() => {});
  render(Harness, { crash: true });
  await expect.element(page.getByRole("navigation")).toBeVisible();
  const alert = page.getByRole("alert");
  await expect.element(alert).toMatchTextContent(/诊断编号：WM-/);
  expect(alert.element().textContent).not.toContain("secret-token");
  expect(log).toHaveBeenCalledWith(
    "WebMux render failure",
    expect.stringMatching(/^WM-/),
  );
  await page.getByRole("button", { name: "重试" }).click();
  await expect.element(page.getByText("已恢复")).toBeVisible();
  await expect.element(alert).not.toBeInTheDocument();
});

test("concurrent load and upload failures remain accessible above input at large text size", async () => {
  await page.viewport(320, 568);
  document.documentElement.style.fontSize = "20px";
  render(Harness);
  await page.getByRole("button", { name: "上传", exact: true }).click();
  const stack = page.getByRole("region", { name: "工作区提示" });
  await expect.element(stack).toMatchTextContent(/扩展加载失败/);
  await expect.element(stack).toMatchTextContent(/工作区不可用/);
  await expect.element(stack).toMatchTextContent(/图片读取失败.*上传超时/s);
  await expect.element(stack).toMatchTextContent(/目录读取失败/);
  const box = stack.element();
  expect(box.scrollHeight).toBeGreaterThan(box.clientHeight);
  expect(box.scrollWidth).toBeLessThanOrEqual(box.clientWidth);
  expect(box.getBoundingClientRect().bottom).toBeLessThanOrEqual(
    page.getByText("输入区").element().getBoundingClientRect().top,
  );
  const strip = page.getByRole("alert", { name: "转发" });
  await expect.element(strip).toMatchTextContent(/地址已占用/);
  expect(
    strip.element().querySelector('[role="alert"], [role="status"]'),
  ).toBeNull();
  await stack
    .getByRole("button", { name: "关闭会话 session1 的上传提示" })
    .click();
  await expect.element(stack).not.toMatchTextContent(/图片读取失败|上传超时/);
  await expect.element(stack).toMatchTextContent(/目录读取失败/);
  await expect
    .element(stack.getByRole("button", { name: "进入会话" }))
    .toBeVisible();
});
