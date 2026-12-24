/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import toast from "react-hot-toast";
import { closeBill } from "@/api/bills";

jest.mock("@/api/bills", () => ({ closeBill: jest.fn() }));
jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { success: jest.fn(), error: jest.fn() },
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));

import CloseBillModal from "./CloseBillModal";

// The shape api/tools/instance.ts rejects with.
const refusal = (code: string) =>
  Object.assign(new Error("refused"), {
    status: 409,
    response: { status: 409, data: { error: "refused", code } },
  });

it.each([
  ["unpaid balance", refusal("bill_unpaid_remaining"), "messages.closeBillUnpaid"],
  ["live kitchen", refusal("bill_live_kitchen"), "messages.closeBillLiveKitchen"],
  ["anything else", new Error("offline"), "messages.closeBillError"],
])("explains a refused close: %s", async (_name, error, message) => {
  jest.spyOn(console, "error").mockImplementation(() => {});
  (closeBill as jest.Mock).mockRejectedValue(error);
  const onClosed = jest.fn();
  render(
    <CloseBillModal
      bill={{ id: 7 }}
      onDismiss={jest.fn()}
      onClosed={onClosed}
      tString={(key) => key}
    />,
  );
  fireEvent.click(screen.getByText("confirmation.closeBillConfirm"));
  await waitFor(() => expect(toast.error).toHaveBeenLastCalledWith(message));
  expect(onClosed).not.toHaveBeenCalled();
});
