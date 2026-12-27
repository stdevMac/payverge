/** @jest-environment jsdom */
import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import toast from "react-hot-toast";
import StaffPinModal, { type StaffPinModalProps } from "./StaffPinModal";
import { requestLoginCode, setStaffPin } from "@/api/staff";
import { queryKeys } from "@/api/queryKeys";

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key.replace("managerPin.set.", ""),
}));
jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { success: jest.fn(), error: jest.fn() },
}));
let mockEmailOff = false;
jest.mock("@/hooks/useInstance", () => ({
  useInstance: () => ({ isOff: () => mockEmailOff }),
}));
jest.mock("@/api/staff", () => ({
  STAFF_PIN_MIN_DIGITS: 4,
  STAFF_PIN_MAX_DIGITS: 6,
  setStaffPin: jest.fn(),
  requestLoginCode: jest.fn(),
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
  mockEmailOff = false;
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
  expect(mockSetPin).toHaveBeenCalledWith(
    7,
    "482915",
    undefined,
    undefined,
  );
  expect(invalidate).toHaveBeenCalledWith({
    queryKey: queryKeys.kiosk.roster("42"),
  });
  // The team list marks people without a PIN.
  expect(invalidate).toHaveBeenCalledWith({
    queryKey: queryKeys.staff.list("42"),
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
  expect(mockSetPin).toHaveBeenCalledWith(7, "4829", "1111", undefined);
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

describe("the first PIN of somebody who may refund", () => {
  const start = async (props: Partial<StaffPinModalProps> = {}) => {
    mockSetPin.mockRejectedValueOnce(apiError("pin_proof_required"));
    const rendered = renderModal({ email: "mara@x.test", ...props });
    type("new", "4829");
    type("confirm", "4829");
    fireEvent.click(save());
    await waitFor(() => expect(mockSetPin).toHaveBeenCalledTimes(1));
    return rendered;
  };

  it("goes on with a code from the email, and hands over the PIN", async () => {
    const onSaved = jest.fn();
    await start({ onSaved });
    expect(await screen.findByText("proof")).toBeInTheDocument();
    expect(screen.queryByRole("alert")).toBeNull();
    expect(save()).toBeDisabled();

    fireEvent.click(screen.getByRole("button", { name: "sendCode" }));
    expect(await screen.findByText("codeSent")).toBeInTheDocument();
    expect(requestLoginCode).toHaveBeenCalledWith({
      email: "mara@x.test",
      business_id: 42,
    });

    mockSetPin.mockRejectedValueOnce(apiError("pin_proof_invalid"));
    type("code", "111111");
    fireEvent.click(save());
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "errors.proofInvalid",
    );
    type("code", "123456");
    fireEvent.click(save());
    await waitFor(() => expect(onSaved).toHaveBeenCalledWith("4829"));
    expect(mockSetPin).toHaveBeenLastCalledWith(
      7,
      "4829",
      undefined,
      "123456",
    );
  });

  it("names the owner when this server sends no email", async () => {
    mockEmailOff = true;
    await start();
    expect(await screen.findByText("proofNoEmail")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "sendCode" })).toBeNull();
    expect(save()).toBeEnabled();
  });

  it("moves the keyboard to the code button, the code and back after a wrong one", async () => {
    let refuse: (reason: unknown) => void = () => undefined;
    mockSetPin.mockReturnValueOnce(
      new Promise((_, reject) => {
        refuse = reject;
      }),
    );
    renderModal({ email: "mara@x.test" });
    type("new", "4829");
    type("confirm", "4829");
    const confirm = screen.getByLabelText("confirm");
    confirm.focus();
    fireEvent.submit(confirm.closest("form") as HTMLFormElement);
    // A disabled field drops the focus out of the dialog.
    expect(confirm).toBeEnabled();
    expect(confirm).toHaveAttribute("readonly");
    await act(async () => refuse(apiError("pin_proof_required")));

    const send = await screen.findByRole("button", { name: "sendCode" });
    await waitFor(() => expect(send).toHaveFocus());
    fireEvent.click(send);
    await waitFor(() => expect(screen.getByLabelText("code")).toHaveFocus());

    mockSetPin.mockRejectedValueOnce(apiError("pin_proof_invalid"));
    type("code", "111111");
    save().focus();
    fireEvent.click(save());
    await screen.findByRole("alert");
    await waitFor(() => expect(screen.getByLabelText("code")).toHaveFocus());
  });
});

it.each(["current_pin_required", "current_pin_invalid"])(
  "moves the keyboard to the current PIN after %s",
  async (code) => {
    mockSetPin.mockRejectedValueOnce(apiError(code));
    renderModal({ requireCurrentPin: code === "current_pin_invalid" });
    if (code === "current_pin_invalid") type("current", "1111");
    type("new", "4829");
    type("confirm", "4829");
    fireEvent.click(save());
    await screen.findByRole("alert");
    await waitFor(() =>
      expect(screen.getByLabelText("current")).toHaveFocus(),
    );
  },
);
