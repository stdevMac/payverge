/** @jest-environment jsdom */
import React from "react";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import * as api from "@/api/print";
import PrintLanguageSetting from "./PrintLanguageSetting";

jest.mock("@/api/print");

const show = (canWrite: boolean, onError = jest.fn()) => {
  render(
    <PrintLanguageSetting
      businessId={42}
      canWrite={canWrite}
      t={(key) => key}
      onError={onError}
    />,
  );
  return onError;
};

const open = async () =>
  userEvent.click(await screen.findByRole("button", { name: /printLanguage/ }));

beforeEach(() => {
  jest.clearAllMocks();
  (api.fetchPrintLanguage as jest.Mock).mockResolvedValue({
    print_language: "en",
  });
});

it("shows the language in use and saves another one", async () => {
  (api.updatePrintLanguage as jest.Mock).mockResolvedValue({
    print_language: "es-AR",
  });
  show(true);
  await open();
  await userEvent.click(
    await screen.findByRole("option", { name: "Español (Argentina)" }),
  );
  expect(api.updatePrintLanguage).toHaveBeenCalledWith(42, "es-AR");
  await waitFor(() =>
    expect(
      screen.getByRole("button", { name: /printLanguage/ }),
    ).toHaveTextContent("Español (Argentina)"),
  );
});

it("keeps the language when saving fails", async () => {
  (api.updatePrintLanguage as jest.Mock).mockRejectedValue(new Error("no"));
  const onError = show(true);
  await open();
  await userEvent.click(await screen.findByRole("option", { name: "Español" }));
  await waitFor(() => expect(onError).toHaveBeenCalled());
  expect(
    screen.getByRole("button", { name: /printLanguage/ }),
  ).toHaveTextContent("English");
});

it("cannot be changed without the permission", async () => {
  show(false);
  expect(
    await screen.findByRole("button", { name: /printLanguage/ }),
  ).toHaveAttribute("data-disabled", "true");
});
