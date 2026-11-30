import { mkdtemp, writeFile, rm } from "node:fs/promises";
import { basename, join } from "node:path";
import { tmpdir } from "node:os";
import { createShell, expect, test } from "./fixtures";

test("recover an external file through the temporary directory", async ({
  page,
  workDir,
}) => {
  const output = await mkdtemp(join(tmpdir(), "agent-output-"));
  try {
    await writeFile(
      join(output, "result.txt"),
      "Agent result outside workspace",
    );
    await createShell(page, "Directory review", workDir);
    await page
      .getByRole("button", { name: "文件树 · Directory review" })
      .click();
    const tree = page.getByRole("region", { name: "文件树", exact: true });
    await tree.getByRole("button", { name: "主目录", exact: true }).click();
    const address = tree.getByRole("textbox", { name: "绝对目录路径" });
    await expect(address).toHaveValue(/\/home$/);
    await tree.getByRole("button", { name: "临时目录", exact: true }).click();
    await tree
      .getByRole("button", { name: basename(output), exact: true })
      .click();
    await expect(address).toHaveValue(output);
    await address.fill(join(output, "missing"));
    await address.press("Enter");
    await expect(tree.getByRole("alert")).toBeVisible();
    await tree.getByRole("button", { name: "result.txt", exact: true }).click();
    await expect(
      page.locator('[data-dock-panel^="reader:"]:visible'),
    ).toContainText("Agent result outside workspace");
  } finally {
    await rm(output, { recursive: true, force: true });
  }
});
