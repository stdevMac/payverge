/** @jest-environment jsdom */

import {
  acceptGeneratedMarketingImage,
  applyGeneratedImageDrafts,
  browserReadablePhotoUrl,
  generationRetryWarning,
  loadGeneratedImageDraft,
  persistGeneratedImageDraft,
  preflightBrowserImage,
  type ImagePreflightResult,
} from "./generatedImageAcceptance";
import type { CampaignSuggestion } from "@/api/marketing";

const PROVIDER_URL = "https://media.example.test/menu_items/ai_generated/combo.jpg";
const RETIRED_PROXY_URL = `/api/marketing-media?u=${encodeURIComponent(PROVIDER_URL)}`;

function readable(
  url: string,
  width = 800,
  height = 1000,
): ImagePreflightResult {
  return { status: "readable", url, width, height };
}

describe("preflightBrowserImage", () => {
  it("reports decode_failed when the image loads but decode() rejects", async () => {
    const result = await preflightBrowserImage(PROVIDER_URL, async () => ({
      naturalWidth: 800,
      naturalHeight: 1000,
      decode: async () => {
        throw new Error("broken image");
      },
    }));
    expect(result).toEqual({ status: "decode_failed", url: PROVIDER_URL });
  });

  it("reports readable dimensions when load and decode succeed", async () => {
    const result = await preflightBrowserImage(PROVIDER_URL, async () => ({
      naturalWidth: 640,
      naturalHeight: 800,
      decode: async () => undefined,
    }));
    expect(result).toEqual({
      status: "readable",
      url: PROVIDER_URL,
      width: 640,
      height: 800,
    });
  });

  it("reports cors_blocked when the browser cannot load the image", async () => {
    const result = await preflightBrowserImage(PROVIDER_URL, async () => null);
    expect(result).toEqual({ status: "cors_blocked", url: PROVIDER_URL });
  });
});

describe("acceptGeneratedMarketingImage", () => {
  it("does not announce success when decode fails", async () => {
    const persist = jest.fn();
    const accepted = await acceptGeneratedMarketingImage({
      providerUrl: PROVIDER_URL,
      businessId: "42",
      suggestionId: "1:combo_deal:date-night",
      preflight: async (url) => ({ status: "decode_failed", url }),
      persist,
    });
    expect(accepted).toEqual({ ok: false, reason: "decode_failed" });
    expect(persist).not.toHaveBeenCalled();
  });

  it("persists the original URL of a readable asset", async () => {
    const persist = jest.fn();
    const accepted = await acceptGeneratedMarketingImage({
      providerUrl: PROVIDER_URL,
      businessId: "42",
      suggestionId: "1:combo_deal:date-night",
      preflight: async (url) => readable(url, 1024, 1280),
      persist,
    });

    expect(accepted.ok).toBe(true);
    if (!accepted.ok) return;
    expect(accepted.draft).toMatchObject({
      url: PROVIDER_URL,
      providerUrl: PROVIDER_URL,
      imageSource: "generated",
      width: 1024,
      height: 1280,
      status: "ready",
    });
    expect(persist).toHaveBeenCalledWith(accepted.draft);
  });

  it("reports a CORS-blocked asset as unreadable, without trying another URL", async () => {
    const persist = jest.fn();
    const preflight = jest.fn(
      async (url: string): Promise<ImagePreflightResult> => ({
        status: "cors_blocked",
        url,
      }),
    );
    const accepted = await acceptGeneratedMarketingImage({
      providerUrl: PROVIDER_URL,
      businessId: "42",
      suggestionId: "1:combo_deal:date-night",
      preflight,
      persist,
    });
    expect(accepted).toEqual({ ok: false, reason: "unreadable" });
    expect(preflight.mock.calls).toEqual([[PROVIDER_URL]]);
    expect(persist).not.toHaveBeenCalled();
  });

  it("does not announce success when persist fails after a readable decode", async () => {
    const accepted = await acceptGeneratedMarketingImage({
      providerUrl: PROVIDER_URL,
      businessId: "42",
      suggestionId: "1:combo_deal:date-night",
      preflight: async (url) => readable(url),
      persist: () => {
        throw new Error("quota");
      },
    });
    expect(accepted).toEqual({ ok: false, reason: "persist_failed" });
  });
});

describe("generated image draft persist + reload", () => {
  it("restores the exact generated asset after reload without another generation", () => {
    persistGeneratedImageDraft({
      suggestionId: "1:combo_deal:date-night",
      businessId: "42",
      url: RETIRED_PROXY_URL,
      providerUrl: PROVIDER_URL,
      imageSource: "generated",
      width: 800,
      height: 1000,
      status: "ready",
      persistedAt: 1,
    });

    const restored = loadGeneratedImageDraft("42", "1:combo_deal:date-night");
    expect(restored?.url).toBe(PROVIDER_URL);
    expect(restored?.imageSource).toBe("generated");

    const suggestions = applyGeneratedImageDrafts(
      [
        {
          id: "1:combo_deal:date-night",
          play: "combo_deal",
          title: "Promote Date Night",
          why_data: "",
          why_factors: [{ key: "photo_ready", value: "1" }],
          source: "bundles",
          copy_angle: "",
          rank: 1,
          image_url: "https://images.unsplash.com/stale.jpg",
          image_source: "bundle",
        } as CampaignSuggestion,
      ],
      "42",
    );

    expect(suggestions[0].image_url).toBe(restored?.url);
    expect(suggestions[0].image_source).toBe("generated");
  });
});

describe("generationRetryWarning", () => {
  it("warns before another paid generation when a ready generated draft exists", () => {
    expect(
      generationRetryWarning({
        hasReadyGeneratedDraft: true,
        lastAcceptanceFailed: false,
        imageSource: "generated",
      }),
    ).toBe("already_ready");
  });

  it("warns when the last paid generation could not be shown", () => {
    expect(
      generationRetryWarning({
        hasReadyGeneratedDraft: false,
        lastAcceptanceFailed: true,
        imageSource: "bundle",
      }),
    ).toBe("failed_delivery");
  });

  it("does not warn on the first unpaid-alternative generation", () => {
    expect(
      generationRetryWarning({
        hasReadyGeneratedDraft: false,
        lastAcceptanceFailed: false,
        imageSource: "bundle",
      }),
    ).toBe("none");
  });
});

describe("browserReadablePhotoUrl", () => {
  it.each([
    PROVIDER_URL,
    "https://images.unsplash.com/photo-1573080496219-bb080dd4f877?w=800",
    "/media/menu_items/combo.jpg",
  ])("loads %s directly, never through a frontend route", (url) => {
    expect(browserReadablePhotoUrl(` ${url} `)).toBe(url);
  });

  it("unwraps saved links to the retired proxy", () => {
    expect(browserReadablePhotoUrl(RETIRED_PROXY_URL)).toBe(PROVIDER_URL);
    expect(browserReadablePhotoUrl("/api/marketing-media?x=1")).toBe("");
  });
});
