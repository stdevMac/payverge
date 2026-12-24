/** @jest-environment node */
import fs from "fs";
import path from "path";
import { lookupGuestTable } from "@/lib/guest/lookupGuestTable";
import { requestGuestTable } from "@/lib/guest/requestGuestTable";
import { setPeerStampNonce } from "@/lib/proxy/peerStamp";

jest.mock("@/lib/guest/lookupGuestTable", () => ({
  lookupGuestTable: jest.fn().mockResolvedValue({ kind: "unavailable" }),
}));
jest.mock("next/headers", () => ({
  headers: async () =>
    new Headers({
      "x-forwarded-for": "1.2.3.4",
      "x-payverge-peer": "nonce;http;198.51.100.9",
    }),
}));

afterEach(() => setPeerStampNonce(null));

it("looks the table up as the visitor, not as an address they sent", async () => {
  setPeerStampNonce("nonce");
  await requestGuestTable("T1");
  expect(lookupGuestTable).toHaveBeenCalledWith("T1", "business", {
    "x-forwarded-for": "198.51.100.9",
  });
});

// React cache() only shares inside a server render, so check the wiring.
it.each(["layout.tsx", "page.tsx", "bill/layout.tsx", "menu/layout.tsx"])(
  "%s uses the lookup shared by the whole request",
  (file) => {
    const source = fs.readFileSync(path.resolve(__dirname, file), "utf8");
    expect(source).toContain("requestGuestTable(tableCode)");
    expect(source).not.toMatch(/[^a-zA-Z]lookupGuestTable\(/);
  },
);
