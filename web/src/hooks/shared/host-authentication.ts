import { cachedAuthStatus } from "../../platform/auth-api";
import { api, primaryApi } from "../../platform/api";
import { HealthSchema } from "../../contracts/schemas";
import { RelayAuthSessionSchema } from "../../contracts/relay-schemas";
import {
  applyRelayAuth,
  resetRelayAuth,
  relayAuthStatus,
  relayAuthRevision,
} from "../../platform/relay-auth";
import { activeHostInheritsAuth } from "../../platform/storage";

/** Restores owner authorization before probing the host; explicit Token login wins. */
export async function prepareHostAuthentication(
  preferToken: boolean,
  signal: AbortSignal,
  current: () => boolean,
  onHealthProbeStart?: () => void,
): Promise<boolean> {
  const restoreOwner =
    !cachedAuthStatus()?.multiUser &&
    !preferToken &&
    location.protocol === "https:";
  if (!restoreOwner) resetRelayAuth();
  const authRevision = relayAuthRevision();
  const authApi = activeHostInheritsAuth() ? primaryApi : api;
  if (restoreOwner) {
    try {
      const session = await authApi(
        "/relay/auth/session",
        RelayAuthSessionSchema,
        "GET",
        undefined,
        signal,
      );
      if (!current()) return false;
      applyRelayAuth(session, authRevision);
      if (session.relay && !session.authenticated) return false;
    } catch {
      // Local-only and older hosts still use the existing Token login.
      if (!current()) return false;
      if (relayAuthStatus().relay) return false;
      resetRelayAuth();
    }
  }
  onHealthProbeStart?.();
  await authApi("/health", HealthSchema, "GET", undefined, signal);
  return true;
}
