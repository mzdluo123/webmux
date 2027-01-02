import { afterEach, beforeEach, expect, test, vi } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { cleanup, render } from "vitest-browser-svelte/pure";
import GitShelfPane from "../../src/components/workspace/GitShelfPane.svelte";
import type {
  GitShelfDetail,
  GitShelfEntry,
} from "../../src/contracts/schemas";

const entry = (id: string, state: GitShelfEntry["state"]): GitShelfEntry => ({
  id,
  name: `条目 ${id}`,
  state,
  worktreeId: "wt",
  worktreePath: "/work/repo",
  branch: "main",
  createdAt: "2026-05-01T10:00:00Z",
  patchSha256: `sha-${id}`,
  patchBytes: 10,
  fileCount: 1,
  additions: 1,
  deletions: 0,
});

const detail = (from: GitShelfEntry): GitShelfDetail => ({
  entry: from,
  files: [
    { path: "a.txt", status: "M", binary: false, additions: 1, deletions: 0 },
  ],
  patchText: "",
  patchTooLarge: true,
});

let target: HTMLElement;

beforeEach(async () => {
  await page.viewport(1280, 720);
  target = document.createElement("div");
  target.style.cssText = "display: flex; height: 700px";
  document.body.append(target);
});
afterEach(async () => {
  await cleanup();
  target.remove();
});

test("an interrupted entry says so and can still be exported, taken back and deleted", async () => {
  const pending = entry("a", "pending");
  const onApply = vi.fn();
  render(GitShelfPane, {
    target,
    props: {
      entries: [pending, entry("b", "complete")],
      selectedId: "a",
      detail: detail(pending),
      full: true,
      onApply,
      onExport: vi.fn(),
      onDelete: vi.fn(),
    },
  });
  await expect.element(page.getByText("需核对")).toBeVisible();
  await expect.element(page.getByText(/这次搁置被中断/)).toBeVisible();
  await expect.element(page.getByText(/搁置架已满/)).toBeVisible();
  // A patch too large for the reader must not look like an empty change.
  await expect.element(page.getByText(/补丁太大/)).toBeVisible();
  await page.getByRole("button", { name: "取回…" }).click();
  expect(onApply).toHaveBeenCalledWith(pending);
  await expect
    .element(page.getByRole("button", { name: "导出补丁" }))
    .toBeEnabled();
  await expect
    .element(page.getByRole("button", { name: "删除条目…" }))
    .toBeEnabled();
});

test("without a writable worktree the shelf can be read and exported only", async () => {
  const complete = entry("a", "complete");
  render(GitShelfPane, {
    target,
    props: {
      entries: [complete],
      selectedId: "a",
      detail: detail(complete),
      onExport: vi.fn(),
    },
  });
  await expect
    .element(page.getByRole("button", { name: "导出补丁" }))
    .toBeVisible();
  expect(page.getByRole("button", { name: "取回…" }).query()).toBeNull();
  expect(page.getByRole("button", { name: "导入补丁…" }).query()).toBeNull();
});
