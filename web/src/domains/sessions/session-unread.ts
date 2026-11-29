import type { SessionInfo } from "../../contracts/schemas";

type Attention = SessionInfo["attention"];

function sameAttention(a: Attention, b: Attention): boolean {
  if (a === b) return true;
  if (!a || !b) return false;
  return (
    a.kind === b.kind &&
    a.source === b.source &&
    a.since === b.since &&
    a.message === b.message
  );
}

/**
 * Reports whether an update flipped only `unread` from false to true without
 * any status, attention, exit, or activity change — indicating a manual "Mark
 * as unread" action (from this browser or another device) rather than an
 * automatic server trigger.
 */
export function isManualUnreadOnlyChange(
  previous: Pick<
    SessionInfo,
    "unread" | "status" | "exitCode" | "attention" | "lastActiveAt"
  >,
  next: Pick<
    SessionInfo,
    "unread" | "status" | "exitCode" | "attention" | "lastActiveAt"
  >,
): boolean {
  return (
    !previous.unread &&
    next.unread &&
    previous.status === next.status &&
    previous.exitCode === next.exitCode &&
    previous.lastActiveAt === next.lastActiveAt &&
    sameAttention(previous.attention, next.attention)
  );
}
