/** @jest-environment jsdom */
import { render, screen } from "@testing-library/react";
import { GuestTranslationProvider } from "@/i18n/GuestTranslationProvider";
import en from "@/i18n/guest-messages/en.json";
import StorefrontAnnouncementBar from "../StorefrontAnnouncementBar";

const t = (key: string) =>
  ({
    "businessPage.announcement.closed": en.businessPage.announcement.closed,
    "businessPage.announcement.specialHours":
      en.businessPage.announcement.specialHours,
    "businessPage.open24Hours": en.businessPage.open24Hours,
  })[key] ?? key;

const text = (
  exception: Partial<
    React.ComponentProps<typeof StorefrontAnnouncementBar>["exception"]
  >,
) => {
  render(
    <GuestTranslationProvider initialLanguage="en" preferInitialLanguage>
      <StorefrontAnnouncementBar
        businessId={1}
        exception={{ exception_date: "2026-12-25", ...exception }}
        t={t}
      />
    </GuestTranslationProvider>,
  );
  return screen
    .getByTestId("storefront-announcement-bar")
    .textContent!.replace(/\s+/g, " ");
};

describe("StorefrontAnnouncementBar", () => {
  beforeEach(() => window.sessionStorage.clear());

  it("says a closed date is closed", () => {
    expect(text({ is_closed: true, open_time: null, close_time: null })).toBe(
      "Closed · Fri, Dec 25",
    );
  });

  it("says closed before the label", () => {
    expect(text({ is_closed: true, label: "Christmas" })).toBe(
      "Closed · Fri, Dec 25 · Christmas",
    );
  });

  it("gives the times of special hours", () => {
    expect(
      text({ is_closed: false, open_time: "12:00", close_time: "15:30" }),
    ).toBe("Special hours · Fri, Dec 25 · 12:00 PM – 3:30 PM");
  });

  it("leaves the times out when there are none", () => {
    expect(text({ is_closed: false, label: "Brunch" })).toBe(
      "Brunch · Fri, Dec 25",
    );
  });
});
