/** @jest-environment jsdom */
import React from "react";
import { render, screen } from "@testing-library/react";
import { guestLangQuery } from "../guestLangQuery";
import { guestVenuePath } from "@/lib/guestVenuePath";
import StorefrontError from "@/app/b/[customUrl]/error";
import DeliveryError from "@/app/delivery/[deliveryNumber]/error";
import ReservationError from "@/app/reservations/[confirmationCode]/error";
import TableError from "@/app/t/[tableCode]/error";
import BillError from "@/app/t/[tableCode]/bill/error";

jest.mock("next/navigation", () => ({
  useParams: () => ({
    customUrl: "casa",
    deliveryNumber: "DEL-1",
    confirmationCode: "ABC",
    tableCode: "T1",
  }),
}));
jest.mock("@/utils/errorLogger", () => ({ logError: jest.fn() }));

const openedAt = (search: string) =>
  window.history.replaceState(null, "", `/x${search}`);

afterEach(() => openedAt(""));

it("passes on only a language the guest pages have", () => {
  openedAt("?lang=ES-ar");
  expect(guestLangQuery()).toBe("?lang=es-AR");
  openedAt("?lang=xx");
  expect(guestLangQuery()).toBe("");
  openedAt("");
  expect(guestLangQuery()).toBe("");
});

it("opens the venue in the language of the page before", () => {
  expect(guestVenuePath("casa", "es-AR")).toBe("/b/casa?lang=es-AR");
  expect(guestVenuePath(undefined, "ar")).toBe("/?lang=ar");
});

it.each([
  ["/b/casa", StorefrontError],
  ["/delivery/DEL-1/track", DeliveryError],
  ["/reservations/ABC", ReservationError],
  ["/t/T1", TableError],
  ["/t/T1", BillError],
])(
  "keeps the language on the way back to %s after an error",
  (path, Boundary) => {
    openedAt("?lang=ar");
    render(<Boundary error={new Error("boom")} reset={() => undefined} />);
    expect(screen.getByRole("link")).toHaveAttribute("href", `${path}?lang=ar`);
  },
);
