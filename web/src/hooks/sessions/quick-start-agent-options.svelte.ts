import { untrack } from "svelte";
import { api, APIError } from "../../platform/api";
import type { ConfigValue } from "../../platform/chat-api";
import {
  LaunchOptionsRequestSchema,
  LaunchOptionsSchema,
  SessionConflictSchema,
  type AgentConnector,
  type ChatConfig as ChatOption,
  type LaunchConfigSummary,
  type Repository,
} from "../../contracts/schemas";

type Probe = {
  agentId: string;
  options?: ChatOption[];
  connector?: AgentConnector;
  done: boolean;
};

export function useQuickStartAgentOptions(
  getAgent: () => LaunchConfigSummary | undefined,
  getRepository: () => Repository | undefined,
  getEdits: () => Record<string, Record<string, ConfigValue>>,
  isDirect: () => boolean = () => false,
) {
  let probe = $state<Probe>();
  const agent = $derived(getAgent());
  const agentId = $derived(agent?.id);
  const targetKnown = $derived(isDirect() || !!getRepository());
  $effect(() => {
    const id = agentId;
    if (!id || !targetKnown) return;
    const repo = untrack(() => (isDirect() ? undefined : getRepository()?.id));
    probe = { agentId: id, done: false };
    const controller = new AbortController();
    api(
      `/launch-configs/${id}/options`,
      LaunchOptionsSchema,
      "POST",
      repo ? { repositoryId: repo } : {},
      controller.signal,
      LaunchOptionsRequestSchema,
    )
      .then((options) => (probe = { agentId: id, options, done: true }))
      .catch((cause) => {
        if (controller.signal.aborted) return;
        const conflict =
          cause instanceof APIError && cause.status === 409
            ? SessionConflictSchema.safeParse(cause.body).data
            : undefined;
        probe = {
          agentId: id,
          connector:
            conflict?.reason === "connector_missing"
              ? conflict.connector
              : undefined,
          done: true,
        };
      });
    return () => controller.abort();
  });
  const probing = $derived(
    !!agent && probe?.agentId === agent.id && !probe.done,
  );
  // The page's option values: the agent's catalog plus edits.
  const catalog = $derived(
    probe?.agentId === agent?.id && probe?.options
      ? probe.options
      : (agent?.chatOptions ?? []),
  );
  const options = $derived<ChatOption[]>(
    catalog.map((option) => {
      const edit = agent ? getEdits()[agent.id]?.[option.id] : undefined;
      return edit ? { ...option, ...edit } : option;
    }),
  );
  return {
    get probing() {
      return probing;
    },
    get options() {
      return options;
    },
    get connectorMissing() {
      return probe && probe.agentId === agent?.id ? probe.connector : undefined;
    },
  };
}
