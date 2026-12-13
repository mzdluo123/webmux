import { afterEach, expect, test, vi } from "vite-plus/test";
import { page, userEvent } from "vite-plus/test/browser";
import { cleanup, render } from "vitest-browser-svelte/pure";
import SecuritySessionsSection from "../../src/components/settings/SecuritySessionsSection.svelte";
import type { AuthSession } from "../../src/contracts/auth-schemas";

afterEach(async () => {
  await cleanup();
  await userEvent.cleanup();
  vi.restoreAllMocks();
});

const sampleSessions: AuthSession[] = [
  {
    id: "sess_current",
    name: "Chrome on macOS",
    rpId: "mux.example.com",
    authMethod: "passkey",
    createdIp: "192.168.1.24",
    lastIp: "192.168.1.24",
    userAgent:
      "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
    current: true,
    createdAt: "2026-12-10T08:00:00Z",
    lastUsedAt: "2026-12-13T14:20:00Z",
    expiresAt: "2027-01-12T14:20:00Z",
  },
  {
    id: "sess_phone",
    name: "Safari on iPhone",
    rpId: "mux.example.com",
    authMethod: "pair",
    createdIp: "203.0.113.15",
    lastIp: "2001:db8:85a3::8a2e:370:7334",
    userAgent:
      "Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1",
    current: false,
    createdAt: "2026-12-11T09:15:00Z",
    lastUsedAt: "2026-12-13T13:05:00Z",
    expiresAt: "2027-01-12T13:05:00Z",
  },
  {
    id: "sess_legacy",
    name: "Firefox on Linux",
    rpId: "localhost",
    current: false,
    createdAt: "2026-12-09T07:00:00Z",
    lastUsedAt: "2026-12-12T18:30:00Z",
    expiresAt: "2027-01-11T18:30:00Z",
  },
];

test("renders IP, sign-in time, last active time, expiry, auth method, and client metadata", async () => {
  const onRevokeSession = vi.fn();
  const onRevokeOthers = vi.fn();
  const onLogout = vi.fn();
  const onRegenerateRecovery = vi.fn();

  render(SecuritySessionsSection, {
    sessions: sampleSessions,
    recoveryCodesRemaining: 4,
    newRecoveryCodes: [],
    busy: false,
    formatDate: (iso?: string) => (iso ? `FMT(${iso})` : ""),
    onRevokeSession,
    onRevokeOthers,
    onLogout,
    onRegenerateRecovery,
  });

  // Device titles and badges.
  await expect.element(page.getByText("Chrome on macOS")).toBeVisible();
  await expect.element(page.getByText("Safari on iPhone")).toBeVisible();
  await expect.element(page.getByText("Firefox on Linux")).toBeVisible();
  await expect
    .element(page.getByText("Passkey", { exact: true }))
    .toBeVisible();
  await expect
    .element(page.getByText("设备配对", { exact: true }))
    .toBeVisible();

  // Same IP shows a single IP row; changed IP shows both last IP and sign-in IP.
  await expect.element(page.getByText("192.168.1.24")).toBeVisible();
  await expect
    .element(page.getByText("2001:db8:85a3::8a2e:370:7334"))
    .toBeVisible();
  await expect.element(page.getByText("203.0.113.15")).toBeVisible();
  await expect
    .element(page.getByText("IP 地址", { exact: true }))
    .toBeVisible();
  await expect
    .element(page.getByText("最近 IP", { exact: true }))
    .toBeVisible();
  await expect
    .element(page.getByText("登录 IP", { exact: true }))
    .toBeVisible();

  // Timestamps are clearly labeled and formatted.
  await expect
    .element(page.getByText("FMT(2026-12-13T14:20:00Z)"))
    .toBeVisible();
  await expect
    .element(page.getByText("FMT(2026-12-10T08:00:00Z)"))
    .toBeVisible();
  await expect
    .element(page.getByText("FMT(2027-01-12T14:20:00Z)"))
    .toBeVisible();

  // Full User-Agent is preserved on title attribute for truncated display.
  const uaCell = page.getByText("Chrome/131.0.0.0", { exact: false });
  await expect.element(uaCell).toBeVisible();
  await expect
    .element(uaCell)
    .toHaveAttribute("title", sampleSessions[0].userAgent!);

  // Revoke button only exists for non-current devices and passes the session ID.
  const revokeButtons = page.getByRole("button", { name: "退出该设备" });
  expect(revokeButtons.elements()).toHaveLength(2);
  await revokeButtons.first().click();
  expect(onRevokeSession).toHaveBeenCalledWith("sess_phone");
});
