import type { Meta, StoryObj } from "@storybook/svelte-vite";
import SecuritySessionsSection from "../src/components/settings/SecuritySessionsSection.svelte";
import type { AuthSession } from "../src/contracts/auth-schemas";

const demoSessions: AuthSession[] = [
  {
    id: "sess_macbook",
    name: "Chrome on macOS",
    rpId: "mux.example.com",
    authMethod: "passkey",
    createdIp: "192.168.1.24",
    lastIp: "192.168.1.24",
    userAgent:
      "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
    current: true,
    createdAt: "2026-12-10T08:15:00Z",
    lastUsedAt: "2026-12-13T14:22:00Z",
    expiresAt: "2027-01-12T14:22:00Z",
  },
  {
    id: "sess_iphone",
    name: "Safari on iPhone",
    rpId: "mux.example.com",
    authMethod: "pair",
    createdIp: "203.0.113.15",
    lastIp: "198.51.100.42",
    userAgent:
      "Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1",
    current: false,
    createdAt: "2026-12-11T09:30:00Z",
    lastUsedAt: "2026-12-13T13:05:00Z",
    expiresAt: "2027-01-12T13:05:00Z",
  },
  {
    id: "sess_workstation",
    name: "Edge on Windows",
    rpId: "localhost",
    authMethod: "password",
    createdIp: "127.0.0.1",
    lastIp: "2001:db8:85a3::8a2e:370:7334",
    userAgent:
      "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 Edg/131.0.0.0",
    current: false,
    createdAt: "2026-12-08T01:45:00Z",
    lastUsedAt: "2026-12-12T18:10:00Z",
    expiresAt: "2027-01-11T18:10:00Z",
  },
];

function formatFixedDate(iso?: string): string {
  if (!iso) return "";
  return iso.replace("T", " ").replace("Z", " UTC");
}

const meta = {
  title: "Settings/Active Devices",
  component: SecuritySessionsSection,
  args: {
    sessions: demoSessions,
    recoveryCodesRemaining: 6,
    newRecoveryCodes: [],
    busy: false,
    formatDate: formatFixedDate,
    onRevokeSession: () => {},
    onRevokeOthers: () => {},
    onLogout: () => {},
    onRegenerateRecovery: () => {},
  },
} satisfies Meta<typeof SecuritySessionsSection>;

export default meta;
type Story = StoryObj<typeof meta>;

export const MultipleDevices: Story = {};
