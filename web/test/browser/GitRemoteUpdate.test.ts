import { afterEach, expect, test, vi } from "vite-plus/test";
import { page } from "vite-plus/test/browser";
import { cleanup, render } from "vitest-browser-svelte/pure";
import GitRemoteUpdateDialog from "../../src/components/workspace/GitRemoteUpdateDialog.svelte";
import type {
  FetchResult,
  GitForcePushPreview,
  GitRemoteBranchDeletePreview,
  GitRemoteUpdateResult,
} from "../../src/contracts/schemas";
import { createGitOperationsController } from "../../src/hooks/workspace/git-operations-controller.svelte";
import { createGitRemoteUpdateController } from "../../src/hooks/workspace/git-remote-update-controller.svelte";
import { repository } from "./shell-fixture";

const oid = (letter: string) => letter.repeat(40);
const commits = (...subjects: string[]) => ({
  total: subjects.length,
  items: subjects.map((subject, index) => ({
    hash: oid(String(index + 1)),
    subject,
    author: "Demo",
    committedAt: "2026-11-19T00:00:00Z",
  })),
});
const target = {
  confirmationId: "first",
  expiresAt: null,
  remote: "origin",
  pushUrl: "https://example.invalid/app.git",
  target: "feat/x",
  expectedOid: oid("a"),
  protection: "" as const,
  lastFetchedAt: "2026-11-19T00:00:00Z",
  sessions: [],
  blockers: [],
  warnings: [],
};
const forcePreview = (
  patch: Partial<GitForcePushPreview> = {},
): GitForcePushPreview => ({
  ...target,
  branch: "feat/x",
  commit: oid("b"),
  replaced: commits("old one", "old two"),
  pushing: commits("rewritten"),
  tags: [],
  tagsMore: 0,
  ...patch,
});
const deletePreview = (
  patch: Partial<GitRemoteBranchDeletePreview> = {},
): GitRemoteBranchDeletePreview => ({
  ...target,
  trackingRef: "refs/remotes/origin/feat/x",
  unmerged: commits(),
  trackers: [{ branch: "feat/x", worktreePaths: ["/demo"] }],
  ...patch,
});
const updated = (
  patch: Partial<GitRemoteUpdateResult> = {},
): GitRemoteUpdateResult => ({
  operationId: "op-1",
  kind: "force_push",
  outcome: "completed",
  summary: "已更新",
  remote: "origin",
  target: "feat/x",
  previousOid: oid("a"),
  remoteOid: oid("b"),
  remoteOidKnown: true,
  recoveryRef: "refs/webmux/recovery/op-1",
  recoveryCommand: "git push restore",
  recoveryExpiresAt: "2026-11-26T00:00:00Z",
  repository: repository({ id: "demo" }),
  ...patch,
});

async function openDialog(
  kind: "force" | "delete",
  handler: (path: string, call: number) => unknown,
  fetchRemotes: () => Promise<FetchResult[] | null> = async () => [],
  onUpdated: () => Promise<void> = async () => {},
) {
  const sent: { path: string; body: Record<string, unknown> }[] = [];
  vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
    const path = String(input).split("/git/").at(-1) ?? "";
    if (path.startsWith("operations")) return Response.json({ operations: [] });
    const body = init?.body ? JSON.parse(String(init.body)) : {};
    sent.push({ path, body });
    return Response.json(
      handler(path, sent.filter((call) => call.path === path).length),
    );
  });
  const update = createGitRemoteUpdateController({
    getRepoId: () => "demo",
    getWorktreeId: () => "main",
    operations: createGitOperationsController({
      getRepoId: () => "demo",
      getWorktreeId: () => "main",
      onOutcomeRestored: () => {},
      onStatusBanner: () => {},
    }),
    fetchRemotes,
    onUpdated,
  });
  void (kind === "force"
    ? update.openForcePush("feat/x")
    : update.openRemoteDelete("refs/remotes/origin/feat/x"));
  await render(GitRemoteUpdateDialog, { update });
  return Object.assign(
    (path: string) =>
      sent.filter((call) => call.path === path).map((call) => call.body),
    { update },
  );
}

const confirm = () => page.getByTestId("git-remote-update-confirm-btn");
const accept = () => page.getByTestId("git-remote-update-ack");
const acceptLoss = () => page.getByTestId("git-remote-update-ack-loss");

afterEach(async () => {
  await cleanup();
  vi.restoreAllMocks();
});

test("shows both sides and needs the update confirmed", async () => {
  const sent = await openDialog("force", (path) =>
    path.endsWith("preview") ? forcePreview() : updated(),
  );
  await expect
    .element(page.getByTestId("git-force-push-replaced"))
    .toMatchTextContent(/old one.*old two/);
  await expect
    .element(page.getByTestId("git-force-push-pushing"))
    .toMatchTextContent(/rewritten/);
  await expect.element(acceptLoss()).not.toBeInTheDocument();
  await expect.element(confirm()).toBeDisabled();
  await accept().click();
  await confirm().click();
  await expect
    .element(page.getByTestId("git-remote-update-recovery-cmd"))
    .toHaveTextContent("git push restore");
  expect(sent("force-push")).toEqual([
    expect.objectContaining({
      confirmationId: "first",
      worktreeId: "main",
      acknowledgeReplaced: true,
      acknowledgeUnknown: false,
    }),
  ]);
});

test("a protected branch has to be typed exactly", async () => {
  const sent = await openDialog("force", (path) =>
    path.endsWith("preview")
      ? forcePreview({ protection: "default", target: "main" })
      : updated(),
  );
  await accept().click();
  const name = page.getByTestId("git-force-push-branch-name");
  for (const typed of ["mai", "Main", "main "]) {
    await name.fill(typed);
    await expect.element(confirm()).toBeDisabled();
  }
  await name.fill("main");
  await confirm().click();
  await expect.poll(() => sent("force-push")[0]?.branchName).toBe("main");
});

test("unknown remote commits are not shown as none", async () => {
  await openDialog("force", (path) =>
    path.endsWith("preview")
      ? forcePreview({ replaced: null })
      : updated({
          recoveryRef: "",
          recoveryCommand: "",
          recoveryExpiresAt: null,
        }),
  );
  const replaced = page.getByTestId("git-force-push-replaced");
  await expect.element(replaced).toMatchTextContent(/未知/);
  await expect.element(replaced).not.toMatchTextContent(/0/);
  await accept().click();
  await expect.element(confirm()).toBeDisabled();
  await acceptLoss().click();
  await confirm().click();
  await expect.element(page.getByText(/因此没有恢复引用/)).toBeVisible();
});

test("a remote that moved leads through a fetch and a new review", async () => {
  let fetched: FetchResult[] | null = [
    { remote: "origin", status: "network", message: "网络不可达" },
  ];
  const sent = await openDialog(
    "force",
    (path, call) =>
      path.endsWith("preview")
        ? forcePreview(
            call > 1 ? { confirmationId: "second", expectedOid: oid("c") } : {},
          )
        : updated({
            outcome: "remote_moved",
            summary: "远端已变化",
            remoteOid: oid("c"),
            remoteOidKnown: false,
            recoveryCommand: "",
          }),
    async () => fetched,
  );
  await accept().click();
  await confirm().click();
  await expect.element(page.getByText("远端已变化")).toBeVisible();
  await expect.element(page.getByText(/cccccccc 不在本地/)).toBeVisible();
  // Nothing goes on by itself, nor after a fetch that failed.
  expect(sent("force-push-preview")).toHaveLength(1);
  const review = page.getByTestId("git-remote-update-fetch-btn");
  await review.click();
  await expect.element(page.getByText(/网络不可达/)).toBeVisible();
  expect(sent("force-push-preview")).toHaveLength(1);

  fetched = [{ remote: "origin", status: "ok", message: "" }];
  await review.click();
  await expect.element(accept()).toBeVisible();
  await expect.element(accept()).not.toBeChecked();
  await expect.element(confirm()).toBeDisabled();
  expect(sent("force-push")).toHaveLength(1);
});

test("deleting asks again for commits only the remote branch holds", async () => {
  const sent = await openDialog("delete", (path) =>
    path.endsWith("preview")
      ? deletePreview({ unmerged: commits("only here") })
      : updated({ kind: "remote_branch_delete", remoteOid: "" }),
  );
  await expect
    .element(page.getByTestId("git-remote-delete-unmerged"))
    .toMatchTextContent(/only here/);
  await expect.element(page.getByText("/demo")).toBeVisible();
  await accept().click();
  await expect.element(confirm()).toBeDisabled();
  await acceptLoss().click();
  await confirm().click();
  await expect
    .poll(() => sent("remote-branch-delete"))
    .toEqual([
      expect.objectContaining({
        acknowledgeDelete: true,
        acknowledgeUnmerged: true,
      }),
    ]);
});

test("a blocked branch cannot be confirmed", async () => {
  await openDialog("delete", () =>
    deletePreview({
      confirmationId: "",
      protection: "default",
      blockers: [
        { code: "protected", message: "origin/main 是远端的默认分支" },
      ],
    }),
  );
  await expect.element(page.getByText(/默认分支/)).toBeVisible();
  await expect.element(accept()).not.toBeInTheDocument();
  await expect.element(confirm()).toBeDisabled();
});

test("the result closes while the page behind it still refreshes", async () => {
  const { update } = await openDialog(
    "force",
    (path) => (path.endsWith("preview") ? forcePreview() : updated()),
    undefined,
    () => new Promise(() => {}),
  );
  await accept().click();
  await confirm().click();
  await page.getByText("关闭", { exact: true }).last().click();
  await expect.poll(() => update.kind).toBeNull();
});
