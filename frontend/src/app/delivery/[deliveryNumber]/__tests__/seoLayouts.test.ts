/** @jest-environment node */

// SEO-0.5: the token-bearing guest delivery pages must never be indexed.
// Both routes are client components, so the robots directive lives in their
// server layouts.
import { generateMetadata as trackMetadataFor } from "../track/layout";
import { generateMetadata as payMetadataFor } from "../pay/layout";

const mockHeaders = new Headers();
jest.mock("next/headers", () => ({ headers: async () => mockHeaders }));
afterEach(() => mockHeaders.delete("x-payverge-locale"));

describe("guest delivery route metadata — noindex (SEO-0.5)", () => {
  it("track layout: noindex + keeps the no-referrer token-leak guard", async () => {
    const trackMetadata = await trackMetadataFor();
    expect(trackMetadata.robots).toEqual(
      expect.objectContaining({ index: false, follow: false }),
    );
    expect(trackMetadata.referrer).toBe("no-referrer");
    expect(trackMetadata.title).toBe("Track Your Delivery | Payverge");
  });

  it("pay layout: noindex with a generic title", async () => {
    const payMetadata = await payMetadataFor();
    expect(payMetadata.robots).toEqual(
      expect.objectContaining({ index: false, follow: false }),
    );
    expect(payMetadata.title).toBe("Complete Your Payment | Payverge");
  });

  it("titles both pages in the guest's language", async () => {
    mockHeaders.set("x-payverge-locale", "de");
    expect((await trackMetadataFor()).title).toBe(
      "Lieferung verfolgen | Payverge",
    );
    expect((await payMetadataFor()).title).toBe(
      "Zahlung abschließen | Payverge",
    );
  });
});
