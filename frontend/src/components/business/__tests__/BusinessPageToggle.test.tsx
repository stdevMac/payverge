/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import "@testing-library/jest-dom";
import { BusinessPageToggle } from "../BusinessPageToggle";

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: jest.requireActual("@/i18n/getTranslation").getTranslation,
}));

describe("BusinessPageToggle", () => {
  it("disables after a plain confirmation that says what stays on", async () => {
    const onToggle = jest.fn().mockResolvedValue(undefined);
    render(<BusinessPageToggle enabled onToggle={onToggle} variant="button" />);

    fireEvent.click(screen.getByRole("button", { name: "Disable page" }));
    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent("Table QR codes keep working");
    expect(screen.queryByRole("textbox")).toBeNull();
    expect(onToggle).not.toHaveBeenCalled();

    const buttons = screen.getAllByRole("button", { name: "Disable page" });
    fireEvent.click(buttons[buttons.length - 1]);
    await waitFor(() => expect(onToggle).toHaveBeenCalledWith(false));
    expect(onToggle).toHaveBeenCalledTimes(1);
  });
});
