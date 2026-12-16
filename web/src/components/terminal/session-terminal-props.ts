import type { ArchivedSession, SessionInfo } from "../../contracts/schemas";
import type { ChatScrollState } from "../../platform/capabilities";
import type { TerminalFeatures } from "../../features/terminal";
import type { sessionPanelIds } from "../../domains/terminal/session-dock";
import type {
  TerminalDrafts,
  TextInsertion,
} from "../../domains/terminal/terminal-draft.svelte";
import type { KeyboardVisibility } from "../../hooks/shared/viewport.svelte";
import type { SessionCacheTier } from "../../domains/sessions/session-cache";

export interface SessionTerminalProps {
  id: string;
  features: TerminalFeatures;
  drafts: TerminalDrafts;
  onUploadNotice: (message: string) => void;
  reopen: (session: SessionInfo) => void;
  visible: boolean;
  active: boolean;
  cacheTier?: SessionCacheTier;
  panels: ReturnType<typeof sessionPanelIds>;
  referenceTarget?: {
    paste: (text: string) => TextInsertion;
    readonly draftEnabled: boolean;
  };
  dockSessionName?: string;
  dockSessionNumber?: number;
  desktop: boolean;
  onactivate: () => void;
  keyboardDismissed: () => boolean;
  keyboardVisibility: () => KeyboardVisibility;
  viewportHeight: () => number;
  oninfo: (info: SessionInfo, connection: string) => void;
  onremoved: () => void;
  onleave?: () => void;
  onarchived: () => void;
  showForwards: () => void;
  feedSession?: SessionInfo;
  initialSeed?: {
    session?: SessionInfo;
    record?: ArchivedSession;
  };
  subscribeRemoved?: (listener: (id: string) => void) => () => void;
  documentScroll?: boolean;
  onscrollstate?: (state: ChatScrollState) => void;
}
