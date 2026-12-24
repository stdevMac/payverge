/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import UnsubscribePage from "./page";

let mockLang = "eng";
jest.mock("next/navigation", () => ({
  useSearchParams: () => new URLSearchParams({ token: "tok", lang: mockLang }),
}));

const mockFetch = jest.fn();
const status = (unsubscribed: boolean) => ({
  ok: true,
  json: async () => ({ email: "o***@example.com", unsubscribed }),
});

beforeEach(() => {
  mockLang = "eng";
  mockFetch.mockReset();
  global.fetch = mockFetch as unknown as typeof fetch;
});

it("lets a person take back an unsubscribe", async () => {
  mockFetch
    .mockResolvedValueOnce(status(false))
    .mockResolvedValue({ ok: true });
  render(<UnsubscribePage />);

  fireEvent.click(await screen.findByRole("button", { name: "Unsubscribe" }));
  fireEvent.click(
    await screen.findByRole("button", { name: "Subscribe again" }),
  );
  expect(
    await screen.findByText("You're subscribed to these emails again."),
  ).toBeInTheDocument();
  expect(screen.queryByRole("button")).toBeNull();
  expect(mockFetch.mock.calls.slice(1).map(([, init]) => init.method)).toEqual(
    ["POST", "DELETE"],
  );
});

it("offers the way back when an old link is opened later, and again after a failure", async () => {
  mockLang = "es";
  mockFetch
    .mockResolvedValueOnce(status(true))
    .mockResolvedValue({ ok: false });
  render(<UnsubscribePage />);

  const again = { name: "Volver a suscribirme" };
  fireEvent.click(await screen.findByRole("button", again));
  expect(
    await screen.findByText("Algo salió mal. Inténtalo de nuevo."),
  ).toBeInTheDocument();
  expect(screen.getByRole("button", again)).toBeEnabled();
  expect(
    screen.queryByRole("button", { name: "Cancelar suscripción" }),
  ).toBeNull();
});
