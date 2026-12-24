/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import toast from "react-hot-toast";
import StaffPinModal, { type StaffPinModalProps } from "./StaffPinModal";
import { setStaffPin } from "@/api/staff";
import { queryKeys } from "@/api/queryKeys";

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key.replace("managerPin.set.", ""),
}));
jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { success: jest.fn(), error: jest.fn() },
}));
jest.mock("@/api/staff", () => ({
  STAFF_PIN_MIN_DIGITS: 4,
  STAFF_PIN_MAX_DIGITS: 6,
  setStaffPin: jest.fn(),
}));

const mockSetPin = setStaffPin as jest.Mock;
const apiError = (code: string) =>
  Object.assign(new Error(code), { response: { data: { code, error: code } } });

function renderModal(props: Partial<StaffPinModalProps> = {}) {
  const qc = new QueryClient();
  const invalidate = jest.spyOn(qc, "invalidateQueries");
  const onClose = jest.fn();
  render(
    <QueryClientProvider client={qc}>
      <StaffPinModal
        isOpen
        onClose={onClose}
        businessId="42"
        staffId={7}
        {...props}
      />
    </QueryClientProvider>,
  );
  return { invalidate, onClose };
}
const type = (label: string, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } });
const save = () => screen.getByRole("button", { name: "save" });

beforeEach(() => {
  jest.clearAllMocks();
  mockSetPin.mockResolvedValue(undefined);
});

it("resets someone's PIN, hides the digits and refreshes the kiosk roster", async () => {
  const { invalidate, onClose } = renderModal({ staffName: "Dana" });
  expect(screen.queryByLabelText("current")).not.toBeInTheDocument();
  expect(screen.getByLabelText("new")).toHaveAttribute("type", "password");

  type("new", "48a2915");
  expect(screen.getByLabelText("new")).toHaveValue("482915");
  type("confirm", "482916");
  expect(save()).toBeDisabled();
  expect(screen.getByText("errors.mismatch")).toBeInTheDocument();
  type("confirm", "482915");
  fireEvent.click(save());

  await waitFor(() => expect(onClose).toHaveBeenCalled());
  expect(mockSetPin).toHaveBeenCalledWith(7, "482915", undefined);
  expect(invalidate).toHaveBeenCalledWith({
    queryKey: queryKeys.kiosk.roster("42"),
  });
  expect(toast.success).toHaveBeenCalledWith("savedFor");
});

it("asks for the current PIN and explains a wrong one without closing", async () => {
  mockSetPin.mockRejectedValue(apiError("current_pin_invalid"));
  const { onClose } = renderModal({ requireCurrentPin: true });
  type("new", "4829");
  type("confirm", "4829");
  expect(save()).toBeDisabled();
  type("current", "1111");
  fireEvent.click(save());

  expect(await screen.findByRole("alert")).toHaveTextContent(
    "errors.currentInvalid",
  );
  expect(mockSetPin).toHaveBeenCalledWith(7, "4829", "1111");
  expect(onClose).not.toHaveBeenCalled();
});

it("explains a lockout", async () => {
  mockSetPin.mockRejectedValue(apiError("RATE_LIMITED"));
  renderModal();
  type("new", "4829");
  type("confirm", "4829");
  fireEvent.click(save());
  expect(await screen.findByRole("alert")).toHaveTextContent("errors.locked");
});

it("asks for the current PIN when the server knows of one", async () => {
  mockSetPin.mockRejectedValue(apiError("current_pin_required"));
  renderModal();
  type("new", "4829");
  type("confirm", "4829");
  fireEvent.click(save());
  expect(await screen.findByLabelText("current")).toBeInTheDocument();
});
