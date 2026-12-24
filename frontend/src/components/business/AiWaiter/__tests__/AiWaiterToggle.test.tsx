/** @jest-environment jsdom */
import React from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";

jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { error: jest.fn(), success: jest.fn() },
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }),
  getTranslation: (key: string) => key,
}));
jest.mock("@/api/tools/instance", () => ({
  axiosInstance: { put: jest.fn() },
}));

import AiWaiterToggle from "../AiWaiterToggle";
import { axiosInstance } from "@/api/tools/instance";

const put = axiosInstance.put as jest.Mock;

describe("AiWaiterToggle", () => {
  it("is usable again after a successful change", async () => {
    put.mockResolvedValue({ data: {} });
    const view = (enabled: boolean) => (
      <AiWaiterToggle
        businessId={42}
        isLocked={false}
        initialEnabled={enabled}
        variant="button"
      />
    );
    const { rerender } = render(view(true));
    fireEvent.click(
      screen.getByRole("button", { name: /button\.disableAiWaiter/ }),
    );
    await act(async () => {
      fireEvent.click(
        await screen.findByRole("button", {
          name: /disableModal\.buttons\.confirm/,
        }),
      );
    });
    expect(put).toHaveBeenCalledWith("/inside/businesses/42", {
      ai_enabled: false,
    });

    // The parent turns it back on (from the activation card).
    rerender(view(false));
    rerender(view(true));
    expect(
      screen.getByRole("button", { name: /button\.disableAiWaiter/ }),
    ).toBeEnabled();
  });
});
