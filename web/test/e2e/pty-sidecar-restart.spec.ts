import { execFile } from "node:child_process";
import { writeFile } from "node:fs/promises";
import { join } from "node:path";
import { promisify } from "node:util";
import type { Page, WebSocket } from "@playwright/test";
import { test, expect, expectTerminalLine, runCommand } from "./fixtures";
import { codeReader, showFileTree } from "./code-dock";

const execFileAsync = promisify(execFile);

const controlBanner = (page: Page) =>
  page.getByRole("status", { name: "终端控制", exact: true });

async function initRepo(dir: string) {
  const git = (...args: string[]) =>
    execFileAsync("git", args, {
      cwd: dir,
      env: {
        ...process.env,
        GIT_AUTHOR_NAME: "WebMux Test",
        GIT_AUTHOR_EMAIL: "test@example.com",
        GIT_COMMITTER_NAME: "WebMux Test",
        GIT_COMMITTER_EMAIL: "test@example.com",
      },
    });
  await git("init", "-b", "main");
  await writeFile(join(dir, "README.md"), "# Sidecar E2E Repo\n");
  await git("add", "README.md");
  await git("commit", "-m", "initial commit");
}

test("ordinary PTY session survives server restart with append resume, worktree association, controller, and artifacts intact", async ({
  page,
  request,
  server,
  workDir,
}, info) => {
  test.skip(
    process.platform === "win32",
    "PTY Sidecar persistence is Unix-only; Windows uses inproc backend",
  );
  test.skip(
    info.project.use.isMobile === true,
    "Desktop layout exercises the side-by-side code and artifacts inspector",
  );

  // Register a real Git repository so worktree association is verified on the
  // very first /ws/sessions snapshot frame after restart.
  await initRepo(workDir);
  const addRepo = await request.post("/api/repositories", {
    data: { path: workDir },
  });
  expect(addRepo.status()).toBe(201);
  const repo = await addRepo.json();

  const triggerPath = join(workDir, "after-restart.flag");
  const createResp = await request.post("/api/sessions", {
    data: {
      cwd: workDir,
      name: "Sidecar Persist",
      cmd: [
        "/bin/bash",
        "-c",
        `printf 'BEFORE_RESTART_MARKER\\n'; while [ ! -e ${JSON.stringify(triggerPath)} ]; do sleep 0.05; done; printf 'WHILE_RECONNECTING_MARKER\\n'; exec cat`,
      ],
    },
  });
  expect(createResp.status()).toBe(201);
  const created = (await createResp.json()).session;
  const id: string = created.id;
  expect(created.workspace?.repositoryId).toBe(repo.id);
  const expectedWorktreeId: string = created.workspace.worktreeId;

  // Upload a session artifact so we can verify artifacts survive restart.
  const uploadResp = await request.post(`/api/sessions/${id}/upload`, {
    multipart: {
      file: {
        name: "persist.txt",
        mimeType: "text/plain",
        buffer: Buffer.from("UPLOAD_SURVIVED_RESTART\n"),
      },
    },
  });
  expect(uploadResp.status()).toBe(201);

  const termSockets: WebSocket[] = [];
  const termPositions = new Map<
    WebSocket,
    Array<{ generation: string; mode: string; start: number; end: number }>
  >();
  const listSnapshots: Array<
    Array<{
      id: string;
      workspace?: { repositoryId?: string; worktreeId?: string };
    }>
  > = [];

  page.on("websocket", (socket) => {
    const url = socket.url();
    if (url.includes(`/ws/s/${id}`)) {
      termSockets.push(socket);
      termPositions.set(socket, []);
      socket.on("framereceived", ({ payload }) => {
        if (
          typeof payload !== "string" &&
          payload.length > 1 &&
          payload[0] === 4
        ) {
          try {
            termPositions
              .get(socket)!
              .push(JSON.parse(payload.subarray(1).toString("utf8")));
          } catch {
            // Ignore malformed test frame
          }
        }
      });
    } else if (url.includes("/ws/sessions")) {
      let capturedFirst = false;
      socket.on("framereceived", ({ payload }) => {
        if (capturedFirst || typeof payload !== "string") return;
        try {
          const msg = JSON.parse(payload);
          if (msg.type === "snapshot" && Array.isArray(msg.sessions)) {
            capturedFirst = true;
            listSnapshots.push(msg.sessions);
          }
        } catch {
          // Ignore non-JSON frame
        }
      });
    }
  });

  await page.goto(`/s/${id}`);
  await expectTerminalLine(page, "BEFORE_RESTART_MARKER");
  await expect(controlBanner(page)).toBeHidden();
  expect(termSockets.length).toBeGreaterThanOrEqual(1);
  const initialTermCount = termSockets.length;
  const initialListSnapshots = listSnapshots.length;

  // Restart the isolated webmux serve process (SIGTERM -> detach -> relaunch).
  const restartPromise = server.restart();
  await writeFile(triggerPath, "go\n");
  await restartPromise;

  // Wait for both /ws/sessions and /ws/s/{id} to reconnect automatically.
  await expect
    .poll(() => listSnapshots.length, { timeout: 15_000 })
    .toBeGreaterThan(initialListSnapshots);
  await expect
    .poll(() => termSockets.length, { timeout: 15_000 })
    .toBeGreaterThan(initialTermCount);

  // 1. First /ws/sessions snapshot frame after restart must contain the
  //    surviving session WITH its worktree association already populated.
  const reconnectedList = listSnapshots.at(-1)!;
  const reconnectedEntry = reconnectedList.find((s) => s.id === id);
  expect(reconnectedEntry).toBeDefined();
  expect(reconnectedEntry?.workspace?.repositoryId).toBe(repo.id);
  expect(reconnectedEntry?.workspace?.worktreeId).toBe(expectedWorktreeId);

  // 2. Reconnected terminal WebSocket must use append incremental resume.
  const reconnectedTerm = termSockets.at(-1)!;
  await expect
    .poll(() => termPositions.get(reconnectedTerm)?.length ?? 0, {
      timeout: 10_000,
    })
    .toBeGreaterThan(0);
  const pos = termPositions.get(reconnectedTerm)![0]!;
  expect(pos.mode).toBe("append");
  expect(pos.generation).toBe(created.generation);

  // 3. Both pre-restart and during-restart lines are visible without clearing screen.
  await expectTerminalLine(page, "BEFORE_RESTART_MARKER");
  await expectTerminalLine(page, "WHILE_RECONNECTING_MARKER");

  // 4. Original browser retains control and can send live input immediately.
  await expect(controlBanner(page)).toBeHidden();
  await runCommand(page, "LIVE_POST_RESTART_ECHO");
  await expectTerminalLine(page, "LIVE_POST_RESTART_ECHO");

  // 5. No phantom attention alert raised by replay recovery.
  const afterInfo = await (await request.get(`/api/sessions/${id}`)).json();
  expect(afterInfo.status).toBe("running");
  expect(afterInfo.attention ?? null).toBeNull();

  // 6. Code workspace and session upload artifacts remain accessible.
  const files = await showFileTree(page);
  const code = codeReader(page);
  await files.getByRole("button", { name: "README.md", exact: true }).click();
  await expect(code.getByText("Sidecar E2E Repo")).toBeVisible();

  await files.getByRole("tab", { name: "临时文件夹", exact: true }).click();
  await files.getByRole("button", { name: "uploads", exact: true }).click();
  await files.getByRole("button", { name: "persist.txt", exact: true }).click();
  await expect(code.getByText("UPLOAD_SURVIVED_RESTART")).toBeVisible();
});
