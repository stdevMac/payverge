/**
 * The visitor's address for a call from the Next server to the backend, which
 * rate-limits on it. Used by the same-origin proxy and by pages that fetch
 * while rendering; without it the backend counts every visitor as one client.
 */
import { readPeerStamp } from "./peerStamp";
import { isTrustedProxy } from "./trustedProxies";

type EnvLike = Readonly<Record<string, string | undefined>>;

/**
 * Headers that name the client's address. Gin reads X-Forwarded-For and
 * X-Real-IP (and CF-Connecting-IP under TRUSTED_PLATFORM); the rest are
 * dropped too so no backend or plugin ever sees a client-chosen value.
 */
export const CLIENT_IDENTITY_HEADERS = [
  "x-forwarded-for",
  "x-real-ip",
  "forwarded",
  "cf-connecting-ip",
  "true-client-ip",
  "x-client-ip",
  "x-cluster-client-ip",
  "fastly-client-ip",
] as const;

/** Append the edge's own address to its X-Forwarded-For chain. */
function appendHop(chain: string | null, peer: string): string {
  const hops = (chain ?? "")
    .split(",")
    .map((hop) => hop.trim())
    .filter(Boolean);
  // Next fills a missing X-Forwarded-For with this same peer (`??=`).
  if (hops.length === 0 || (hops.length === 1 && hops[0] === peer)) return peer;
  return `${hops.join(", ")}, ${peer}`;
}

/**
 * Client identity headers to send upstream for one incoming request.
 *
 * In a route handler a client-sent X-Forwarded-For and the one Next fills from
 * the socket (`??=`) look alike, so only the stamped socket peer counts. A peer
 * in FRONTEND_TRUSTED_PROXIES is an edge that owns these headers; anyone else
 * gets exactly its socket address. Without a stamp (boot, internal
 * image-optimizer fetches) nothing is forwarded and the backend sees the
 * frontend's own address.
 */
export function visitorAddressHeaders(
  incoming: Headers,
  env: EnvLike = process.env,
): Record<string, string> {
  const peer = readPeerStamp(incoming);
  if (!peer) return {};
  if (!isTrustedProxy(peer.address, env)) {
    return { "x-forwarded-for": peer.address };
  }
  const out: Record<string, string> = {};
  for (const name of CLIENT_IDENTITY_HEADERS) {
    const value = incoming.get(name);
    if (value) out[name] = value;
  }
  out["x-forwarded-for"] = appendHop(
    incoming.get("x-forwarded-for"),
    peer.address,
  );
  return out;
}
