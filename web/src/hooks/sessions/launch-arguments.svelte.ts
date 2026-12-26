import { parseArgs } from "../../platform/api";

// A launch override belongs to one agent config, not the custom command or
// the next session. Drafts survive project changes and failed submissions.
export function launchArguments(agentConfigId: () => string | undefined) {
  const drafts = $state<Record<string, string>>({});
  const text = $derived(drafts[agentConfigId() ?? ""] ?? "");
  const argv = $derived.by(() => {
    if (!text.trim()) return undefined;
    try {
      return parseArgs(text);
    } catch {
      return null;
    }
  });
  return {
    get text() {
      return text;
    },
    set text(value: string) {
      const id = agentConfigId();
      if (id) drafts[id] = value;
    },
    get argv() {
      return argv;
    },
  };
}
