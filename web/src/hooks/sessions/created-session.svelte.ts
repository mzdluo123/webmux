import { SessionInfoSchema, type SessionInfo } from "../../contracts/schemas";
import { createFailure } from "../../domains/sessions/session-conflict";
import { api, hostApi, navigate } from "../../platform/api";
import { openHostSession } from "../shared/shell.svelte";

// Where the new-session dialog goes once its session exists. A create that
// failed after the session started leaves it running: sending again would
// make a second one, so the dialog only offers to open the first.
export function useCreatedSession(options: {
  baseUrl: string | null;
  targetHostId: string | undefined;
  /** Takes the session instead of navigating to it, as a split does. */
  oncreated: () => ((session: SessionInfo) => void) | undefined;
  onerror: (err: unknown) => void;
}) {
  let leftover = $state("");

  function enter(session: SessionInfo) {
    const oncreated = options.oncreated();
    if (oncreated) oncreated(session);
    else if (options.targetHostId)
      openHostSession(options.targetHostId, session);
    else navigate("/s/" + session.id);
  }
  async function openLeftover() {
    const path = `/sessions/${leftover}`;
    try {
      enter(
        options.baseUrl
          ? await hostApi(
              options.baseUrl,
              path,
              SessionInfoSchema,
              "GET",
              undefined,
              undefined,
              { ignoreAuthEvent: true },
            )
          : await api(path, SessionInfoSchema),
      );
    } catch (err) {
      options.onerror(err);
    }
  }
  return {
    /** Opens the session a failed create left running, when there is one. */
    get openLeftover() {
      return leftover ? openLeftover : undefined;
    },
    failed(err: unknown) {
      leftover = createFailure(err)?.sessionId ?? "";
    },
    enter,
  };
}
