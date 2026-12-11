import type { z } from "zod";
import type { SessionEventSchema, SessionInfo } from "../../contracts/schemas";

/** Apply a list frame without importing workspace or archive implementations. */
export function applySessionEvent(
  sessions: SessionInfo[],
  event: z.infer<typeof SessionEventSchema>,
): SessionInfo[] {
  if (event.type === "snapshot") {
    const timestamps = new Map<string, number>();
    for (const session of event.sessions) {
      timestamps.set(session.id, Date.parse(session.createdAt));
    }
    return [...event.sessions].sort(
      (a, b) =>
        (timestamps.get(b.id) ?? 0) - (timestamps.get(a.id) ?? 0) ||
        a.id.localeCompare(b.id),
    );
  }
  if (event.type === "forwards") return sessions;
  const id = event.type === "removed" ? event.id : event.session.id;
  const index = sessions.findIndex((session) => session.id === id);
  if (event.type === "removed")
    return index === -1
      ? sessions
      : sessions.filter((session) => session.id !== id);
  const next = [...sessions];
  if (index !== -1) {
    if (sessions[index]!.createdAt === event.session.createdAt) {
      next[index] = event.session;
      return next;
    }
    next.splice(index, 1);
  }
  const targetTime = Date.parse(event.session.createdAt);
  const position = next.findIndex((session) => {
    const diff = Date.parse(session.createdAt) - targetTime;
    return (diff || event.session.id.localeCompare(session.id)) < 0;
  });
  next.splice(position === -1 ? next.length : position, 0, event.session);
  return next;
}
