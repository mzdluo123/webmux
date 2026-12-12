import { spawn } from "node:child_process";
import { once } from "node:events";
import { mkdtemp, mkdir, realpath, rm, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { delimiter, join } from "node:path";
import { setTimeout as delay } from "node:timers/promises";

function signalChild(child, signal) {
  try {
    child.kill(signal);
  } catch (error) {
    if (error.code !== "ESRCH") throw error;
  }
}

async function stopChild(child) {
  if (!child?.pid || child.exitCode !== null || child.signalCode !== null)
    return;
  const exited = once(child, "exit");
  signalChild(child, "SIGTERM");
  const deadline = setTimeout(() => signalChild(child, "SIGKILL"), 15_000);
  deadline.unref();
  try {
    await exited;
  } finally {
    clearTimeout(deadline);
  }
}

/**
 * @typedef {object} E2EServer
 * @property {string} baseURL
 * @property {string} apiURL
 * @property {string} workDir
 * @property {string} stateDir
 * @property {string} config TOML path, for `webmux --config` CLI commands
 * @property {Record<string, string>} env the backend's environment
 * @property {() => Promise<void>} restart
 * @property {() => string} logs
 * @property {() => Promise<void>} close
 */

// Every Playwright worker owns a real server and a fresh HOME, config and cwd.
// Port zero asks the OS to allocate ports; no local developer server is reused.
// The fake agents (global-setup) come first on PATH as omp, opencode, codex,
// codex-acp, claude and claude-agent-acp, with a session store private to this
// server that survives its restarts. Connector-missing cases use an isolated
// per-config PATH instead of changing this shared agent directory.
// All built-in features run enabled; stateFiles optionally pre-populates state_dir.
/** @param {{noGit?: boolean, token?: string, onboarding?: boolean, requireSetupCode?: boolean, stateFiles?: Record<string, string>, tunnel?: {cloudflared: string, enabled?: boolean}}} options @returns {Promise<E2EServer & {setupCode?: string, setupURL?: string}>} */
export async function startE2EServer({
  noGit = false,
  token = "",
  onboarding = false,
  requireSetupCode = false,
  tunnel,
  stateFiles,
} = {}) {
  const binary = process.env.WEBMUX_E2E_BINARY;
  const agents = process.env.WEBMUX_E2E_AGENTS;
  if (!binary || !agents)
    throw new Error(
      "Run E2E through playwright.config.ts to build the backend",
    );
  // macOS tmpdir() sits behind /var -> /private/var; the server reports
  // canonical paths, so expectations must start from the canonical root.
  const root = await realpath(await mkdtemp(join(tmpdir(), "webmux-e2e-")));
  const workDir = join(root, "work");
  const home = join(root, "home");
  const config = join(root, "config.toml");
  const stateDir = join(root, "state");
  let backend;
  let closing;
  let env;
  let backendOutput = "";
  const logs = () => `Go backend:\n${backendOutput}`;
  const runStopKill = () =>
    new Promise((resolve) => {
      const killer = spawn(
        binary,
        ["stop", "--config", config, "--kill-sessions", "--timeout", "5s"],
        { cwd: workDir, stdio: "ignore", env },
      );
      const timer = setTimeout(() => {
        signalChild(killer, "SIGKILL");
        resolve(false);
      }, 8_000);
      timer.unref();
      killer.once("exit", (code) => {
        clearTimeout(timer);
        resolve(code === 0);
      });
      killer.once("error", () => {
        clearTimeout(timer);
        resolve(false);
      });
    });
  const close = () =>
    (closing ??= (async () => {
      try {
        const stoppedCleanly = await runStopKill();
        await stopChild(backend);
        if (!stoppedCleanly) {
          await runStopKill();
        }
      } finally {
        await rm(root, { recursive: true, force: true });
      }
    })());
  const interrupted = () => {
    void close().finally(() => process.exit(130));
  };
  process.once("SIGINT", interrupted);
  process.once("SIGTERM", interrupted);
  try {
    await Promise.all([
      mkdir(workDir),
      mkdir(home),
      mkdir(stateDir),
      writeFile(
        config,
        `listen = "127.0.0.1:0"\ntoken = ${JSON.stringify(token)}\ndefault_cwd = ${JSON.stringify(workDir)}\nstate_dir = ${JSON.stringify(stateDir)}\nidle_after_seconds = 30\n` +
          `\n[p2p]\nport_mapping = false\nstun_servers = []\n` +
          (tunnel
            ? `\n[tunnel]\nenabled = ${tunnel.enabled ?? false}\ncloudflared = ${JSON.stringify(tunnel.cloudflared)}\n`
            : ""),
      ),
    ]);
    if (stateFiles) {
      await Promise.all(
        Object.entries(stateFiles).map(([name, body]) =>
          writeFile(join(stateDir, name), body, { mode: 0o600 }),
        ),
      );
    }
    /** @type {Record<string, string>} */
    env = {
      PATH: noGit
        ? join(root, "no-git")
        : [agents, process.env.PATH ?? "/usr/bin:/bin"].join(delimiter),
      HOME: home,
      XDG_CONFIG_HOME: join(home, ".config"),
      TMPDIR: root,
      SHELL: "/bin/bash",
      LANG: "C.UTF-8",
      LC_ALL: "C.UTF-8",
      PS1: "webmux-e2e$ ",
      // Apple's /bin/bash otherwise prints a zsh migration banner.
      BASH_SILENCE_DEPRECATION_WARNING: "1",
      HISTFILE: "/dev/null",
      FAKEAGENT_STORE: join(root, "agent-sessions"),
      // Native readers see only this server's synthetic transcripts.
      FAKEAGENT_HISTORY_HOME: home,
    };
    // /etc/profile on Linux distros can reset PATH, PS1 and PROMPT_COMMAND for
    // login shells (`bash -l -i`); restore the isolated fixture values after it
    // runs so E2E shells behave deterministically across hosts.
    await writeFile(
      join(home, ".bash_profile"),
      `export PATH=${JSON.stringify(env.PATH)}\nPS1='webmux-e2e$ '\nunset PROMPT_COMMAND\n`,
    );
    async function launchBackend(listen) {
      const outputStart = backendOutput.length;
      const extraArgs = [];
      if (!token && !onboarding) extraArgs.push("--insecure-no-auth");
      if (requireSetupCode) extraArgs.push("--require-setup-code");
      if (listen) extraArgs.push("--listen", listen);
      backend = spawn(binary, ["--config", config, ...extraArgs], {
        cwd: workDir,
        stdio: ["ignore", "pipe", "pipe"],
        env,
      });
      backend.stdout.on("data", (chunk) => (backendOutput += chunk));
      backend.stderr.on("data", (chunk) => (backendOutput += chunk));
      let spawnError;
      backend.on("error", (error) => (spawnError = error));
      const deadline = Date.now() + 30_000;
      let address;
      while (
        !(address = backendOutput
          .slice(outputStart)
          .match(/address=(127\.0\.0\.1:\d+)/)?.[1])
      ) {
        if (spawnError) throw spawnError;
        if (backend.exitCode !== null || backend.signalCode !== null)
          throw new Error("Go backend exited before listening");
        if (Date.now() > deadline)
          throw new Error("Timed out waiting for Go backend address");
        await delay(50);
      }
      if (onboarding) {
        if (requireSetupCode) {
          const setupDeadline = Date.now() + 10_000;
          while (
            !backendOutput.slice(outputStart).includes("Setup code:") &&
            Date.now() < setupDeadline
          ) {
            await delay(50);
          }
        }
        const statusResp = await fetch(`http://${address}/api/auth/status`, {
          signal: AbortSignal.timeout(10_000),
        });
        if (!statusResp.ok)
          throw new Error(`Backend auth status returned ${statusResp.status}`);
        return address;
      }
      const health = await fetch(`http://${address}/api/health`, {
        headers: token ? { Authorization: `Bearer ${token}` } : {},
        signal: AbortSignal.timeout(10_000),
      });
      if (!health.ok)
        throw new Error(`Backend health returned ${health.status}`);
      return address;
    }
    const address = await launchBackend();
    const port = address.split(":")[1];
    const apiURL = `http://${address}`;
    const baseURL = onboarding ? `http://localhost:${port}` : apiURL;
    const setupCode = backendOutput.match(/Setup code:\s+(\S+)/)?.[1];
    const setupURL = backendOutput.match(/WebMux setup:\s+(\S+)/)?.[1];
    return {
      baseURL,
      apiURL,
      workDir,
      stateDir,
      config,
      env,
      setupCode,
      setupURL,
      logs,
      async restart() {
        await stopChild(backend);
        await launchBackend(address);
      },
      async close() {
        try {
          await close();
        } finally {
          process.removeListener("SIGINT", interrupted);
          process.removeListener("SIGTERM", interrupted);
        }
      },
    };
  } catch (error) {
    await close();
    process.removeListener("SIGINT", interrupted);
    process.removeListener("SIGTERM", interrupted);
    throw new Error(`${error.message}\n${logs()}`, { cause: error });
  }
}
