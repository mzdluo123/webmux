import { APIError } from "../../platform/api";
import { errorMessage } from "../../platform/error";
import { sessionConflict } from "../../domains/sessions/session-conflict";
import { sessionPins } from "../../domains/sessions/session-pins.svelte";
import { resumesOnOpen } from "../../domains/sessions/archived";
import type {
  AgentConnector,
  ArchivedSession,
  HybridRelease,
  SessionInfo,
} from "../../contracts/schemas";
import {
  openHostPage,
  openHostSession,
  type Shell,
} from "../../hooks/shared/shell.svelte";
import { resolvePeerBaseUrl } from "./sidebar-host-items";
import { m } from "$lib/paraglide/messages.js";

export interface SidebarChatBridge {
  recordTitle(record: ArchivedSession): string;
  connectorMissingText(connector: AgentConnector): string;
  archiveRecord(id: string, baseUrl?: string | null): Promise<void>;
  removeRecord(id: string, baseUrl?: string | null): Promise<void>;
  resumeSession(
    id: string,
    view: SessionInfo["view"],
    choice?: undefined,
    baseUrl?: string | null,
  ): Promise<
    | { status: "resumed"; session: SessionInfo }
    | {
        status: "connector_missing";
        message: string;
        connector: AgentConnector;
      }
    | { status: string }
  >;
}

/** Coordinates archive, delete and resume flows for active and peer hosts in AppSidebar. */
export function createSidebarArchiveActions(options: {
  shell: Shell;
  hasWorkspace: () => boolean;
  chat: () => SidebarChatBridge | undefined;
}) {
  const { shell, hasWorkspace, chat } = options;
  let resuming = $state("");
  let resumeErrorFn = $state<(() => string) | null>(null);
  const resumeError = $derived(resumeErrorFn?.() ?? "");
  let removing = $state<{ record: ArchivedSession; hostId?: string } | null>(
    null,
  );
  let removeOpen = $state(false);
  let rebuilding = $state<{
    record: ArchivedSession;
    released: HybridRelease;
  } | null>(null);

  const hostBaseUrl = (hostId?: string) =>
    resolvePeerBaseUrl(shell.hostSources, shell.activeHostId, hostId);

  const recordTitle = (record: ArchivedSession) =>
    chat()?.recordTitle(record) ?? record.title;

  function askRemove(record: ArchivedSession, hostId?: string) {
    removing = { record, hostId };
    removeOpen = true;
  }

  async function archiveDormant(record: ArchivedSession, hostId?: string) {
    const bridge = chat();
    if (!bridge) return;
    resumeErrorFn = null;
    const baseUrl = hostBaseUrl(hostId);
    try {
      await bridge.archiveRecord(record.id, baseUrl);
      if (!baseUrl) {
        sessionPins.refreshEnded(record.id);
        shell.archiveSignal.emit(record.id);
      }
      await shell.refreshHostArchived(hostId ?? shell.activeHostId);
    } catch (err) {
      const cause = errorMessage(err);
      resumeErrorFn = () =>
        m.s1_archive_session_failed({
          title: recordTitle(record),
          error: cause,
        });
    }
  }

  async function confirmRemove() {
    const bridge = chat();
    const target = removing;
    removeOpen = false;
    if (!target || !bridge) return;
    const { record, hostId } = target;
    const baseUrl = hostBaseUrl(hostId);
    resumeErrorFn = null;
    try {
      await bridge.removeRecord(record.id, baseUrl);
      if (!baseUrl) {
        sessionPins.refreshEnded(record.id);
        shell.drafts.remove(record.id);
      }
      await shell.refreshHostArchived(hostId ?? shell.activeHostId);
    } catch (err) {
      const cause = errorMessage(err);
      resumeErrorFn = () =>
        m.s1_record_delete_failed({
          title: recordTitle(record),
          error: cause,
        });
    }
  }

  async function resume(record: ArchivedSession, hostId?: string) {
    const bridge = chat();
    if (!bridge) return;
    resuming = record.id;
    resumeErrorFn = null;
    const targetHost = hostId ?? shell.activeHostId;
    const baseUrl = hostBaseUrl(targetHost);
    try {
      const outcome = await bridge.resumeSession(
        record.id,
        record.view,
        undefined,
        baseUrl,
      );
      if (outcome.status === "resumed" && "session" in outcome) {
        void shell.refreshHostArchived(targetHost);
        openHostSession(targetHost, outcome.session);
      } else if (
        outcome.status === "connector_missing" &&
        "connector" in outcome &&
        "message" in outcome
      ) {
        const message = outcome.message;
        const connector = outcome.connector;
        resumeErrorFn = () =>
          m.s1_connector_missing_combined({
            message,
            detail: bridge.connectorMissingText(connector),
          });
      } else {
        openHostPage(targetHost, `/s/${record.id}`);
      }
    } catch (err) {
      if (sessionConflict(err)?.reason === "not_archived") {
        void shell.refreshHostArchived(targetHost);
        openHostPage(targetHost, `/s/${record.id}`);
        return;
      }
      if (err instanceof APIError && err.status === 404) {
        void shell.refreshHostArchived(targetHost);
      }
      const cause = errorMessage(err);
      resumeErrorFn = () =>
        m.s1_resume_session_failed({ title: record.title, error: cause });
    } finally {
      resuming = "";
    }
  }

  function open(record: ArchivedSession, hostId?: string) {
    if (resumesOnOpen(record)) {
      openHostSession(hostId, record);
      return;
    }
    if (record.released && !hasWorkspace()) {
      resumeErrorFn = () => m.s1_archive_requires_workspace_feature();
    } else if (record.released) {
      const released = record.released;
      shell.runHostWorkspaceAction(hostId ?? shell.activeHostId, () => {
        rebuilding = { record, released };
      });
    } else {
      void resume(record, hostId);
    }
  }

  function rebuilt() {
    const target = rebuilding;
    rebuilding = null;
    if (!target) return;
    void shell.repositories?.refresh();
    void shell.archived?.refresh();
    void resume(target.record);
  }

  return {
    get resuming() {
      return resuming;
    },
    get resumeError() {
      return resumeError;
    },
    get removing() {
      return removing;
    },
    get removeOpen() {
      return removeOpen;
    },
    set removeOpen(value: boolean) {
      removeOpen = value;
    },
    get rebuilding() {
      return rebuilding;
    },
    set rebuilding(
      value: { record: ArchivedSession; released: HybridRelease } | null,
    ) {
      rebuilding = value;
    },
    recordTitle,
    askRemove,
    archiveDormant,
    confirmRemove,
    open,
    rebuilt,
  };
}
