/** @jest-environment jsdom */
import {
  readCryptoInflight,
  writeCryptoInflight,
  clearCryptoInflight,
  CRYPTO_INFLIGHT_KEY,
  type CryptoInflight,
} from "./cryptoPaymentResume";

const REC: CryptoInflight = {
  billToken: "B-77",
  txHash: "0xhash",
  quoteToken: "tok.x",
  confirmed: false,
};

const KEY = `${CRYPTO_INFLIGHT_KEY}:B-77`;
const DAY = 24 * 60 * 60 * 1000;

describe("cryptoPaymentResume", () => {
  beforeEach(() => {
    localStorage.clear();
    sessionStorage.clear();
  });

  it("round-trips a record for the matching bill", () => {
    writeCryptoInflight(REC);
    // write stamps a savedAt for TTL bookkeeping; the rest round-trips verbatim.
    expect(readCryptoInflight("B-77")).toEqual(
      expect.objectContaining(REC),
    );
  });

  it("returns null when the stored bill does not match the requested bill", () => {
    writeCryptoInflight(REC);
    expect(readCryptoInflight("B-99")).toBeNull();
  });

  it("returns null and does not throw on corrupt JSON", () => {
    localStorage.setItem(KEY, "{not json");
    expect(readCryptoInflight("B-77")).toBeNull();
  });

  it("returns null when a required field is missing or wrong-typed", () => {
    localStorage.setItem(
      KEY,
      JSON.stringify({ billToken: "B-77", txHash: 123, quoteToken: "t", confirmed: false }),
    );
    expect(readCryptoInflight("B-77")).toBeNull();
  });

  it("clear removes the key", () => {
    writeCryptoInflight(REC);
    clearCryptoInflight("B-77");
    expect(localStorage.getItem(KEY)).toBeNull();
  });

  it("round-trips an optional cross-chain lifiRouteId", () => {
    const xc: CryptoInflight = { ...REC, lifiRouteId: "route-1" };
    writeCryptoInflight(xc);
    const read = readCryptoInflight("B-77");
    expect(read).toEqual(expect.objectContaining(xc));
    expect(read?.lifiRouteId).toBe("route-1");
  });

  it("accepts a record without lifiRouteId (direct-USDC flow)", () => {
    writeCryptoInflight(REC);
    expect(readCryptoInflight("B-77")?.lifiRouteId).toBeUndefined();
  });

  it("keeps a sent transfer long after its 30-minute quote lapsed", () => {
    // Dropping it would show a normal Pay button for a bill already paid.
    writeCryptoInflight({ ...REC, savedAt: Date.now() - 6 * DAY });
    expect(readCryptoInflight("B-77")?.txHash).toBe("0xhash");
  });

  it("evicts a record older than the housekeeping bound", () => {
    writeCryptoInflight({ ...REC, savedAt: Date.now() - 8 * DAY });
    expect(readCryptoInflight("B-77")).toBeNull();
    expect(localStorage.getItem(KEY)).toBeNull();
  });

  it("keeps the records of two bills apart", () => {
    writeCryptoInflight(REC);
    writeCryptoInflight({ ...REC, billToken: "B-88", txHash: "0xsecond" });
    clearCryptoInflight("B-88");
    expect(readCryptoInflight("B-77")?.txHash).toBe("0xhash");
    expect(readCryptoInflight("B-88")).toBeNull();
  });

  it("does not throw when storage is blocked", () => {
    const setItem = jest
      .spyOn(Storage.prototype, "setItem")
      .mockImplementation(() => {
        throw new Error("blocked");
      });
    const log = jest.spyOn(console, "error").mockImplementation(() => {});
    expect(() => writeCryptoInflight(REC)).not.toThrow();
    setItem.mockRestore();
    log.mockRestore();
  });

  it("stamps savedAt on write so a TTL check is possible", () => {
    const before = Date.now();
    writeCryptoInflight(REC);
    const stored = JSON.parse(
      localStorage.getItem(KEY) as string,
    );
    expect(typeof stored.savedAt).toBe("number");
    expect(stored.savedAt).toBeGreaterThanOrEqual(before);
  });

  it("evicts a stored record without savedAt (cannot prove freshness)", () => {
    localStorage.setItem(KEY, JSON.stringify(REC));
    expect(readCryptoInflight("B-77")).toBeNull();
    expect(localStorage.getItem(KEY)).toBeNull();
  });

  it("rejects a record keyed by billNumber instead of billToken", () => {
    localStorage.setItem(
      KEY,
      JSON.stringify({
        billNumber: "B-77",
        txHash: "0xhash",
        quoteToken: "tok.x",
        confirmed: true,
        savedAt: Date.now(),
      }),
    );
    expect(readCryptoInflight("B-77")).toBeNull();
  });

  it("round-trips the cross-chain source identity (token symbol + chain name + id)", () => {
    // The backend's idempotency match compares SourceToken/SourceChain EXACTLY,
    // so a remount-resume must replay the persisted source identity verbatim.
    const xc: CryptoInflight = {
      ...REC,
      lifiRouteId: "route-1",
      sourceToken: "WETH",
      sourceChain: "Polygon",
      sourceChainId: 137,
    };
    writeCryptoInflight(xc);
    const read = readCryptoInflight("B-77");
    expect(read).toEqual(expect.objectContaining(xc));
    expect(read?.sourceToken).toBe("WETH");
    expect(read?.sourceChain).toBe("Polygon");
    expect(read?.sourceChainId).toBe(137);
  });

  describe("a transfer sent from the 1.0.3 page (sessionStorage, bare key)", () => {
    const LEGACY = { ...REC, savedAt: Date.now() };
    const storeLegacy = (record: object) =>
      sessionStorage.setItem(CRYPTO_INFLIGHT_KEY, JSON.stringify(record));

    it("is found after the upgrade and moved to the new key once", () => {
      storeLegacy(LEGACY);
      expect(readCryptoInflight("B-77")).toEqual(LEGACY);
      expect(sessionStorage.getItem(CRYPTO_INFLIGHT_KEY)).toBeNull();
      expect(JSON.parse(localStorage.getItem(KEY) as string)).toEqual(LEGACY);
      clearCryptoInflight("B-77");
      expect(readCryptoInflight("B-77")).toBeNull();
    });

    it("is left alone when it belongs to another bill", () => {
      storeLegacy(LEGACY);
      expect(readCryptoInflight("B-99")).toBeNull();
      clearCryptoInflight("B-99");
      expect(localStorage).toHaveLength(0);
      expect(readCryptoInflight("B-77")?.txHash).toBe("0xhash");
    });

    it("does not replace or lose out to a newer record of the same bill", () => {
      storeLegacy(LEGACY);
      writeCryptoInflight({ ...REC, txHash: "0xnewer" });
      expect(readCryptoInflight("B-77")?.txHash).toBe("0xnewer");
      clearCryptoInflight("B-77");
      // The old transfer was never reported, so it is resumed next.
      expect(readCryptoInflight("B-77")?.txHash).toBe("0xhash");
    });

    it("drops a stale or corrupt record", () => {
      storeLegacy({ ...LEGACY, savedAt: Date.now() - 8 * DAY });
      expect(readCryptoInflight("B-77")).toBeNull();
      expect(sessionStorage.getItem(CRYPTO_INFLIGHT_KEY)).toBeNull();
      sessionStorage.setItem(CRYPTO_INFLIGHT_KEY, "{not json");
      expect(readCryptoInflight("B-77")).toBeNull();
    });

    it("keeps the old record while the new one cannot be stored", () => {
      storeLegacy(LEGACY);
      const setItem = jest
        .spyOn(Storage.prototype, "setItem")
        .mockImplementation(() => {
          throw new Error("blocked");
        });
      const log = jest.spyOn(console, "error").mockImplementation(() => {});
      expect(readCryptoInflight("B-77")?.txHash).toBe("0xhash");
      expect(readCryptoInflight("B-77")?.txHash).toBe("0xhash");
      clearCryptoInflight("B-77");
      expect(readCryptoInflight("B-77")).toBeNull();
      setItem.mockRestore();
      log.mockRestore();
    });
  });
});
