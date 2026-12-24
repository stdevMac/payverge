/** @jest-environment node */
import { fetchGuestTableCatalog } from "@/lib/guest/fetchGuestTableCatalog";
import { lookupGuestTable } from "@/lib/guest/lookupGuestTable";
import { lookupStorefront } from "@/lib/storefront/lookupStorefront";
import {
  fetchStorefrontBusiness,
  fetchStorefrontMenuPayload,
} from "@/lib/storefront/serverData";
import { PEER_STAMP_HEADER, formatPeerStamp, setPeerStampNonce } from "./peerStamp";
import { visitorAddressHeaders } from "./visitorAddress";

const NONCE = "test-nonce-0123456789";
const spoofed = {
  "x-forwarded-for": "1.2.3.4",
  "x-real-ip": "1.2.3.5",
  "cf-connecting-ip": "1.2.3.7",
};
const incoming = (peer?: string, nonce = NONCE) =>
  new Headers({
    ...spoofed,
    ...(peer
      ? { [PEER_STAMP_HEADER]: formatPeerStamp(nonce, "http", peer) }
      : {}),
  });

beforeEach(() => setPeerStampNonce(NONCE));
afterEach(() => setPeerStampNonce(null));

describe("visitorAddressHeaders", () => {
  it("ignores addresses the visitor sends", () => {
    expect(visitorAddressHeaders(incoming("198.51.100.9"), {})).toEqual({
      "x-forwarded-for": "198.51.100.9",
    });
  });

  it("sends nothing without a genuine stamp", () => {
    expect(visitorAddressHeaders(incoming(), {})).toEqual({});
    expect(
      visitorAddressHeaders(incoming("198.51.100.9", "guessed"), {}),
    ).toEqual({});
  });

  it("keeps a trusted edge's chain and appends the edge", () => {
    expect(
      visitorAddressHeaders(incoming("10.1.2.3"), {
        FRONTEND_TRUSTED_PROXIES: "10.0.0.0/8",
      }),
    ).toEqual({ ...spoofed, "x-forwarded-for": "1.2.3.4, 10.1.2.3" });
  });
});

describe("pages that fetch while rendering", () => {
  const realFetch = global.fetch;
  const realUrl = process.env.API_URL;
  afterEach(() => {
    global.fetch = realFetch;
    if (realUrl === undefined) delete process.env.API_URL;
    else process.env.API_URL = realUrl;
  });

  const visitor = { "x-forwarded-for": "198.51.100.9" };
  it.each([
    ["table", () => lookupGuestTable("T1", "business", visitor)],
    ["table menu", () => fetchGuestTableCatalog("T1", visitor)],
    ["venue lookup", () => lookupStorefront("aurora", visitor)],
    ["venue", () => fetchStorefrontBusiness("aurora", "es", visitor)],
    ["venue menu", () => fetchStorefrontMenuPayload("aurora", "es", visitor)],
  ])("count the %s read against the visitor", async (_label, read) => {
    process.env.API_URL = "http://api.test/api/v1";
    const fetchMock = jest
      .fn()
      .mockImplementation(async () => new Response("{}", { status: 200 }));
    global.fetch = fetchMock as unknown as typeof fetch;
    await read();
    expect(fetchMock.mock.calls[0][1].headers).toEqual(visitor);
  });
});
