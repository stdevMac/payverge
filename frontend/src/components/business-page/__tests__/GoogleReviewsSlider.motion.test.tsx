/** @jest-environment jsdom */
import { act, fireEvent, render, screen } from "@testing-library/react";
import React from "react";
import GoogleReviewsSlider from "../GoogleReviewsSlider";
import { getBusinessGoogleReviews } from "@/api/googleReviews";

let mockCurrentLanguage = "en";

jest.mock("@/api/googleReviews", () => ({
  getBusinessGoogleReviews: jest.fn().mockResolvedValue({
    reviews: Array.from({ length: 5 }, (_, i) => ({
      author_name: `Reviewer ${i}`,
      rating: 5,
      relative_time_description: "1 week ago",
      text: "Great",
    })),
  }),
}));

jest.mock("@/i18n/GuestTranslationProvider", () => ({
  useGuestTranslation: () => ({
    // Deliberately new every render: provider callback identity must not cause
    // an API reload loop when the translated fallback text is unchanged.
    t: (k: string, params?: { n: number }) =>
      `${mockCurrentLanguage}:${k}${params ? `:${params.n}` : ""}`,
    currentLanguage: mockCurrentLanguage,
  }),
}));

const getBusinessGoogleReviewsMock = getBusinessGoogleReviews as jest.Mock;

beforeEach(() => {
  jest.useFakeTimers();
  mockCurrentLanguage = "en";
  getBusinessGoogleReviewsMock.mockClear();
  Object.defineProperty(window, "matchMedia", {
    writable: true,
    value: jest.fn().mockImplementation((q: string) => ({
      matches: q.includes("reduce"),
      media: q,
      addEventListener: jest.fn(),
      removeEventListener: jest.fn(),
      onchange: null,
      addListener: jest.fn(),
      removeListener: jest.fn(),
      dispatchEvent: jest.fn(),
    })),
  });
});

afterEach(() => {
  jest.useRealTimers();
});

describe("GoogleReviewsSlider reduced motion", () => {
  test("does not schedule auto-slide intervals when prefers-reduced-motion is set", async () => {
    const setIntervalSpy = jest.spyOn(global, "setInterval");
    await act(async () => {
      render(
        <GoogleReviewsSlider
          businessName="x"
          customUrl="x"
          googlePlaceId="abc"
          googleReviewsEnabled
           
          designSettings={{ primaryColor: "#000", secondaryColor: "#111" }}
        />,
      );
    });
    await act(async () => {
      jest.advanceTimersByTime(0);
    });
    expect(setIntervalSpy).not.toHaveBeenCalled();
    setIntervalSpy.mockRestore();
  });

  test("reloads once with the fresh locale without looping on t identity", async () => {
    const props = {
      businessName: "x",
      customUrl: "cafe",
      googlePlaceId: "abc",
      googleReviewsEnabled: true,
      designSettings: { primaryColor: "#000", secondaryColor: "#111" },
    };
    let view: ReturnType<typeof render>;
    await act(async () => {
      view = render(<GoogleReviewsSlider {...props} />);
    });
    expect(getBusinessGoogleReviewsMock).toHaveBeenCalledTimes(1);
    expect(getBusinessGoogleReviewsMock).toHaveBeenLastCalledWith("cafe", "en");

    mockCurrentLanguage = "es";
    await act(async () => {
      view!.rerender(<GoogleReviewsSlider {...props} />);
    });

    expect(getBusinessGoogleReviewsMock).toHaveBeenCalledTimes(2);
    expect(getBusinessGoogleReviewsMock).toHaveBeenLastCalledWith("cafe", "es");
  });
});

describe("GoogleReviewsSlider controls", () => {
  test("names every control, marks the current dot and gives dots a 24px target", async () => {
    await act(async () => {
      render(
        <GoogleReviewsSlider
          businessName="x"
          customUrl="x"
          googlePlaceId="abc"
          googleReviewsEnabled
          designSettings={{ primaryColor: "#000", secondaryColor: "#111" }}
        />,
      );
    });
    const reviews = "en:businessPage.reviews";
    for (const button of screen.getAllByRole("button")) {
      expect(button).toHaveAccessibleName();
    }
    const dots = screen.getAllByRole("button", {
      name: new RegExp(`${reviews}.goToReview:\\d`),
    });
    expect(dots.length).toBeGreaterThan(1);
    dots.forEach((dot) => expect(dot).toHaveClass("h-6", "w-6"));
    expect(dots[0]).toHaveAttribute("aria-current", "true");

    fireEvent.click(
      screen.getByRole("button", { name: `${reviews}.nextReview` }),
    );
    expect(dots[0]).not.toHaveAttribute("aria-current");
    expect(dots[1]).toHaveAttribute("aria-current", "true");
    fireEvent.click(
      screen.getByRole("button", { name: `${reviews}.previousReview` }),
    );
    expect(dots[0]).toHaveAttribute("aria-current", "true");
  });
});

describe("GoogleReviewsSlider position", () => {
  const show = async (googleBusinessUrl?: string) => {
    let view!: ReturnType<typeof render>;
    await act(async () => {
      view = render(
        <GoogleReviewsSlider
          businessName="x"
          customUrl="x"
          googlePlaceId="abc"
          googleBusinessUrl={googleBusinessUrl}
          googleReviewsEnabled
          designSettings={{ primaryColor: "#000", secondaryColor: "#111" }}
        />,
      );
    });
    return view;
  };

  test.each([
    ["en", "-"],
    ["ar", ""],
  ])("moves by a card and its gap in %s", async (language, sign) => {
    mockCurrentLanguage = language;
    window.innerWidth = 1280;
    const { container } = await show();
    fireEvent.click(
      screen.getByRole("button", { name: /reviews.nextReview/ }),
    );
    expect(
      container.querySelector<HTMLElement>(".flex.gap-6")?.style.transform,
    ).toBe(`translateX(calc(${sign}1 * (100% + 24px) / 3))`);
  });

  test("does not ask for a first review when Google did not answer", async () => {
    getBusinessGoogleReviewsMock.mockResolvedValueOnce({
      reviews: [],
      error_code: "upstream_unavailable",
    });
    await show("https://maps.example.test/venue");
    expect(screen.queryByText(/beFirstReview/)).not.toBeInTheDocument();
    expect(screen.getByRole("link", { name: /viewOnGoogle/ })).toHaveAttribute(
      "href",
      "https://maps.example.test/venue",
    );
  });

  test("hides the section when the request fails and there is no Google link", async () => {
    const consoleError = jest.spyOn(console, "error").mockImplementation();
    getBusinessGoogleReviewsMock.mockRejectedValueOnce(new Error("down"));
    const { container } = await show();
    expect(container).toBeEmptyDOMElement();
    consoleError.mockRestore();
  });

  test("still asks for a first review when there are none", async () => {
    getBusinessGoogleReviewsMock.mockResolvedValueOnce({ reviews: [] });
    await show("https://maps.example.test/venue");
    expect(screen.getByText(/beFirstReview/)).toBeInTheDocument();
  });
});
