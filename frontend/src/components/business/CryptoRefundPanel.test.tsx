/**
 * @jest-environment jsdom
 */
import React from "react";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { CryptoRefundPanel } from "./CryptoRefundPanel";
import type { Payment } from "@/api/bills";
import type { Dollars } from "@/types/money";

const mockGetDest = jest.fn();
const mockList = jest.fn();
const mockRequest = jest.fn();
const mockApprove = jest.fn();
const mockSubmit = jest.fn();
const mockReject = jest.fn();
const mockUnsigned = jest.fn();

jest.mock("@/api/bills", () => {
  const actual = jest.requireActual("@/api/bills");
  return {
    ...actual,
    getPaymentRefundDestination: (...args: unknown[]) => mockGetDest(...args),
    listCryptoRefunds: (...args: unknown[]) => mockList(...args),
    requestCryptoRefund: (...args: unknown[]) => mockRequest(...args),
    approveCryptoRefund: (...args: unknown[]) => mockApprove(...args),
    rejectCryptoRefund: (...args: unknown[]) => mockReject(...args),
    submitCryptoRefundTx: (...args: unknown[]) => mockSubmit(...args),
    getCryptoRefundUnsignedRequest: (...args: unknown[]) => mockUnsigned(...args),
  };
});

jest.mock("@/components/business/managerPin/ManagerPinProvider", () => ({
  useWithManagerPin: () => ({
    withManagerPin: (fn: (pin: string) => Promise<unknown>) => fn("1234"),
  }),
}));

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => {
    const map: Record<string, string> = {
      "billManager.cryptoRefund.title": "On-chain crypto refund",
      "billManager.cryptoRefund.subtitle": "Noncustodial refunds",
      "billManager.cryptoRefund.manualSupportRequired":
        "Refund requires manual support",
      "billManager.cryptoRefund.errors.detailsFailed": "Details failed",
      "billManager.cryptoRefund.irreversibleNotice": "Irreversible once confirmed",
      "billManager.cryptoRefund.labels.destination": "Verified destination",
      "billManager.cryptoRefund.labels.network": "Network",
      "billManager.cryptoRefund.labels.refundable": "Refundable",
      "billManager.cryptoRefund.labels.refunded": "Refunded",
      "billManager.cryptoRefund.labels.explorer": "View on explorer",
      "billManager.cryptoRefund.labels.txHash": "Transaction hash",
      "billManager.cryptoRefund.labels.txHashHint": "Paste hash",
      "billManager.cryptoRefund.labels.txHashCorrectionHint":
        "No transaction found, paste the correct hash",
      "billManager.cryptoRefund.labels.reason": "Reason",
      "billManager.cryptoRefund.labels.reasonPlaceholder": "Why?",
      "billManager.cryptoRefund.actions.request": "Request on-chain refund",
      "billManager.cryptoRefund.actions.approve": "Approve",
      "billManager.cryptoRefund.actions.reject": "Reject",
      "billManager.cryptoRefund.actions.submitTx": "Submit transaction hash",
      "billManager.cryptoRefund.pin.requestTitle": "Confirm",
      "billManager.cryptoRefund.pin.requestDescription": "Request",
      "billManager.cryptoRefund.pin.approveTitle": "Approve",
      "billManager.cryptoRefund.pin.approveDescription": "Approve",
      "billManager.cryptoRefund.pin.rejectTitle": "Reject",
      "billManager.cryptoRefund.pin.rejectDescription": "Reject",
      "billManager.cryptoRefund.pin.submitTitle": "Submit",
      "billManager.cryptoRefund.pin.submitDescription": "Submit",
      "billManager.cryptoRefund.toasts.requested": "Requested",
      "billManager.cryptoRefund.toasts.approved": "Approved",
      "billManager.cryptoRefund.toasts.rejected": "Rejected",
      "billManager.cryptoRefund.toasts.submitted": "Submitted not refunded",
      "billManager.cryptoRefund.errors.loadFailed": "Load failed",
      "billManager.cryptoRefund.errors.manualSupport": "Manual support",
      "billManager.cryptoRefund.errors.reasonTooShort": "Reason short",
      "billManager.cryptoRefund.errors.insufficientBalance": "No balance",
      "billManager.cryptoRefund.errors.requestFailed": "Request failed",
      "billManager.cryptoRefund.errors.approveFailed": "Approve failed",
      "billManager.cryptoRefund.errors.rejectFailed": "Reject failed",
      "billManager.cryptoRefund.errors.invalidTxHash": "Bad hash",
      "billManager.cryptoRefund.errors.submitFailed": "Submit failed",
      // M11d: raw enums / the English honest_lifecycle_label are no longer
      // rendered; each status maps to a translated, tone-colored StatusChip.
      "billManager.cryptoRefund.status.requested": "Requested",
      "billManager.cryptoRefund.status.approved": "Approved",
      "billManager.cryptoRefund.status.awaiting_signature": "Awaiting signature",
      "billManager.cryptoRefund.status.submitted": "Submitted",
      "billManager.cryptoRefund.status.confirming": "Confirming",
      "billManager.cryptoRefund.status.confirmed": "Confirmed",
      "billManager.cryptoRefund.status.failed": "Failed",
      "billManager.cryptoRefund.status.rejected": "Rejected",
      "billManager.cryptoRefund.status.cancelled": "Cancelled",
    };
    return map[key] ?? key;
  },
}));

jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { success: jest.fn(), error: jest.fn() },
}));

let mockStaff = { isStaff: false, permissions: [] as string[] };
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => mockStaff,
}));

const payment: Payment = {
  id: 7,
  bill_id: 3,
  amount: 25 as Dollars,
  tip_amount: 0 as Dollars,
  currency: "USD",
  status: "confirmed",
  payment_method: "crypto",
  created_at: new Date().toISOString(),
  updated_at: new Date().toISOString(),
};

describe("CryptoRefundPanel", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    mockStaff = { isStaff: false, permissions: [] };
  });

  it("shows manual support when destination evidence is missing", async () => {
    mockGetDest.mockResolvedValue({
      payment_id: 7,
      has_evidence: false,
      manual_support_required: true,
    });
    mockList.mockResolvedValue([]);

    render(
      <CryptoRefundPanel
        businessId={9}
        billId={3}
        payment={payment}
        onRefresh={jest.fn()}
      />,
    );

    await waitFor(() => {
      expect(screen.getByText(/manual support/i)).toBeInTheDocument();
    });
  });

  it("never labels submitted as refunded", async () => {
    mockGetDest.mockResolvedValue({
      payment_id: 7,
      has_evidence: true,
      manual_support_required: false,
      chain_id: 84532,
      token: "USDC",
      amount_base_units: 5_000_000,
      masked_address: "0xdead…beef",
      refundable_base_units: 5_000_000,
    });
    mockList.mockResolvedValue([
      {
        id: 1,
        business_id: 9,
        bill_id: 3,
        payment_id: 7,
        chain_id: 84532,
        token: "USDC",
        amount_base_units: 5_000_000,
        masked_recipient: "0xdead…beef",
        recipient_override: false,
        reason: "test",
        status: "submitted",
        honest_lifecycle_label: "Transaction submitted — not yet refunded",
        idempotency_key: "x",
        confirmations: 0,
        manual_tx_hash_required: true,
        requested_by: "owner",
        requested_at: new Date().toISOString(),
        created_at: new Date().toISOString(),
        updated_at: new Date().toISOString(),
      },
    ]);

    render(
      <CryptoRefundPanel
        businessId={9}
        billId={3}
        payment={payment}
        onRefresh={jest.fn()}
      />,
    );

    // M11d: a submitted refund shows the translated "Submitted" status chip
    // (amber/warn tone), never the completed "Refunded" chip.
    await waitFor(() => {
      expect(screen.getByText("Submitted")).toBeInTheDocument();
    });
    // The solid "Refunded" chip is only for confirmed.
    expect(screen.queryByText("Refunded")).not.toBeInTheDocument();
  });

  const confirmingRefund = (canCorrect: boolean) => ({
    id: 14,
    business_id: 9,
    bill_id: 3,
    payment_id: 7,
    chain_id: 84532,
    token: "USDC",
    amount_base_units: 5_000_000,
    masked_recipient: "0xdead…beef",
    recipient_override: false,
    reason: "refund",
    status: "confirming",
    honest_lifecycle_label: "Confirming",
    idempotency_key: "k",
    submitted_tx_hash: `0x${"a".repeat(64)}`,
    confirmations: 0,
    manual_tx_hash_required: false,
    can_correct_tx_hash: canCorrect,
    requested_by: "owner",
    requested_at: new Date().toISOString(),
    created_at: new Date().toISOString(),
    updated_at: new Date().toISOString(),
  });

  it.each([true, false])(
    "offers a corrected hash only when the submitted one has no transaction (%s)",
    async (canCorrect) => {
      mockGetDest.mockResolvedValue({
        payment_id: 7,
        has_evidence: true,
        manual_support_required: false,
        chain_id: 84532,
        token: "USDC",
        refundable_base_units: 5_000_000,
        masked_address: "0xdead…beef",
      });
      mockList.mockResolvedValue([confirmingRefund(canCorrect)]);
      mockSubmit.mockResolvedValue({});
      render(
        <CryptoRefundPanel
          businessId={9}
          billId={3}
          payment={payment}
          onRefresh={jest.fn()}
        />,
      );
      expect(await screen.findByText("Confirming")).toBeInTheDocument();
      expect(screen.queryByText("Request on-chain refund")).toBeNull();
      if (!canCorrect) {
        expect(screen.queryByLabelText("Transaction hash")).toBeNull();
        return;
      }
      expect(
        screen.getByText("No transaction found, paste the correct hash"),
      ).toBeInTheDocument();
      const corrected = `0x${"b".repeat(64)}`;
      await userEvent.type(
        screen.getByLabelText("Transaction hash"),
        corrected,
      );
      await userEvent.click(
        screen.getByRole("button", { name: "Submit transaction hash" }),
      );
      await waitFor(() => expect(mockSubmit).toHaveBeenCalled());
      expect(mockSubmit.mock.calls[0].slice(0, 3)).toEqual([9, 14, corrected]);
    },
  );

  describe("while a submitted hash is being checked", () => {
    const evidence = { payment_id: 7, has_evidence: true };
    const refundIn = (status: string, last_error?: string) => ({
      ...confirmingRefund(false),
      status,
      last_error,
    });
    const renderPanel = async (onRefresh = jest.fn()) => {
      render(
        <CryptoRefundPanel
          businessId={9}
          billId={3}
          payment={payment}
          onRefresh={onRefresh}
        />,
      );
      await act(async () => {});
      return onRefresh;
    };
    const tick = () =>
      act(async () => {
        await jest.advanceTimersByTimeAsync(15_000);
      });
    beforeEach(() => {
      jest.useFakeTimers();
      mockGetDest.mockResolvedValue(evidence);
      mockUnsigned.mockRejectedValue(new Error("not needed"));
    });
    afterEach(() => {
      jest.useRealTimers();
      mockUnsigned.mockReset();
    });

    it("shows a failed check without reopening the bill, then stops", async () => {
      mockList.mockResolvedValue([refundIn("submitted")]);
      const onRefresh = await renderPanel();
      expect(screen.getByText("Submitted")).toBeInTheDocument();

      mockList.mockResolvedValue([refundIn("failed", "wrong amount")]);
      await tick();
      expect(screen.getByText("Failed")).toBeInTheDocument();
      expect(screen.getByText("wrong amount")).toBeInTheDocument();
      expect(screen.getByLabelText("Transaction hash")).toBeInTheDocument();
      expect(onRefresh).toHaveBeenCalledTimes(1);

      const calls = mockList.mock.calls.length;
      await tick();
      expect(mockList).toHaveBeenCalledTimes(calls);
    });

    it("keeps the panel when a background check cannot load", async () => {
      mockList.mockResolvedValue([refundIn("confirming")]);
      const onRefresh = await renderPanel();
      mockList.mockRejectedValue(new Error("offline"));
      await tick();
      expect(screen.getByText("Confirming")).toBeInTheDocument();
      expect(screen.queryByText("Load failed")).toBeNull();
      expect(onRefresh).not.toHaveBeenCalled();
    });

    it("does not poll in a hidden tab", async () => {
      mockList.mockResolvedValue([refundIn("confirming")]);
      await renderPanel();
      const hidden = jest.spyOn(document, "hidden", "get").mockReturnValue(true);
      await tick();
      expect(mockList).toHaveBeenCalledTimes(1);
      hidden.mockRestore();
    });
  });

  it.each(["approved", "awaiting_signature"])(
    "cancels a refund that was approved but not sent (%s)",
    async (status) => {
      mockGetDest.mockResolvedValue({ payment_id: 7, has_evidence: true });
      mockUnsigned.mockRejectedValue(new Error("not needed"));
      mockList.mockResolvedValue([{ ...confirmingRefund(false), status }]);
      mockReject.mockResolvedValue({});
      const onAction = jest.fn();
      render(
        <CryptoRefundPanel
          businessId={9}
          billId={3}
          payment={payment}
          onRefresh={jest.fn()}
          onAction={onAction}
        />,
      );
      const key = "billManager.cryptoRefund.";
      await userEvent.click(
        await screen.findByRole("button", { name: `${key}actions.cancel` }),
      );
      // Nothing is cancelled before the owner confirms that no USDC was sent.
      expect(screen.getByText(`${key}cancelConfirm`)).toBeInTheDocument();
      expect(mockReject).not.toHaveBeenCalled();
      await userEvent.click(
        screen.getByRole("button", { name: `${key}actions.confirmCancel` }),
      );
      await waitFor(() => expect(onAction).toHaveBeenCalled());
      expect(mockReject.mock.calls[0].slice(0, 3)).toEqual([
        9,
        14,
        `${key}cancelReason`,
      ]);
    },
  );

  it("shows Refunded chip only for confirmed status", async () => {
    mockGetDest.mockResolvedValue({
      payment_id: 7,
      has_evidence: true,
      manual_support_required: false,
      chain_id: 84532,
      token: "USDC",
      amount_base_units: 5_000_000,
      masked_address: "0xdead…beef",
      refundable_base_units: 0,
    });
    mockList.mockResolvedValue([
      {
        id: 2,
        business_id: 9,
        bill_id: 3,
        payment_id: 7,
        chain_id: 84532,
        token: "USDC",
        amount_base_units: 5_000_000,
        masked_recipient: "0xdead…beef",
        recipient_override: false,
        reason: "done",
        status: "confirmed",
        honest_lifecycle_label: "Refunded (on-chain confirmed)",
        idempotency_key: "y",
        confirmations: 3,
        manual_tx_hash_required: false,
        requested_by: "owner",
        requested_at: new Date().toISOString(),
        created_at: new Date().toISOString(),
        updated_at: new Date().toISOString(),
      },
    ]);

    render(
      <CryptoRefundPanel
        businessId={9}
        billId={3}
        payment={payment}
        onRefresh={jest.fn()}
      />,
    );

    await waitFor(() => {
      expect(screen.getByText("Refunded")).toBeInTheDocument();
    });
  });

  it("blocks request when insufficient balance", async () => {
    const toast = require("react-hot-toast").default;
    mockGetDest.mockResolvedValue({
      payment_id: 7,
      has_evidence: true,
      manual_support_required: false,
      chain_id: 84532,
      token: "USDC",
      amount_base_units: 5_000_000,
      masked_address: "0xdead…beef",
      refundable_base_units: 0,
    });
    mockList.mockResolvedValue([]);

    render(
      <CryptoRefundPanel
        businessId={9}
        billId={3}
        payment={payment}
        onRefresh={jest.fn()}
      />,
    );

    await waitFor(() => {
      expect(screen.getByText(/Request on-chain refund/i)).toBeInTheDocument();
    });

    const reason = screen.getByLabelText(/Reason/i);
    await userEvent.type(reason, "guest wants money back");
    await userEvent.click(screen.getByText(/Request on-chain refund/i));

    await waitFor(() => {
      expect(toast.error).toHaveBeenCalled();
    });
    expect(mockRequest).not.toHaveBeenCalled();
  });

  describe("a refund the owner still has to send", () => {
    const TO = "0x1111111111111111111111111111111111111111";
    const FROM = "0x2222222222222222222222222222222222222222";
    const TOKEN = "0x3333333333333333333333333333333333333333";
    const renderPanel = (status: string) => {
      mockGetDest.mockResolvedValue({
        payment_id: 7,
        has_evidence: true,
        manual_support_required: false,
        chain_id: 84532,
        token: "USDC",
        refundable_base_units: 5_000_000,
        masked_address: "0x1111…1111",
      });
      mockList.mockResolvedValue([{ ...confirmingRefund(false), status }]);
      mockUnsigned.mockResolvedValue({
        refund_id: 14,
        chain_id: 84532,
        token: "USDC",
        token_address: TOKEN,
        from: FROM,
        to: TO,
        amount_base_units: 5_250_000,
        message: "Sign and submit",
      });
      render(
        <CryptoRefundPanel
          businessId={9}
          billId={3}
          payment={payment}
          onRefresh={jest.fn()}
        />,
      );
    };

    it.each(["approved", "awaiting_signature", "failed"])(
      "shows the full transfer after a reload (%s)",
      async (status) => {
        renderPanel(status);
        expect(await screen.findByText(TO)).toBeInTheDocument();
        expect(screen.getByText(FROM)).toBeInTheDocument();
        expect(screen.getByText(TOKEN)).toBeInTheDocument();
        expect(screen.getByText("5.25")).toBeInTheDocument();
        expect(mockUnsigned).toHaveBeenCalledWith(9, 14);
      },
    );

    it("copies the full recipient", async () => {
      const user = userEvent.setup();
      const writeText = jest
        .spyOn(navigator.clipboard, "writeText")
        .mockResolvedValue(undefined);
      renderPanel("approved");
      await screen.findByText(TO);
      await user.click(
        screen.getByRole("button", { name: /labels\.copy: .*sendTo/ }),
      );
      expect(writeText).toHaveBeenCalledWith(TO);
    });

    it("keeps the rest of the panel when the details cannot be loaded", async () => {
      renderPanel("approved");
      mockUnsigned.mockReset();
      mockUnsigned.mockRejectedValueOnce(new Error("boom"));
      expect(await screen.findByText("Details failed")).toBeInTheDocument();
      expect(screen.getByText("Approved")).toBeInTheDocument();
      expect(screen.getByLabelText("Transaction hash")).toBeInTheDocument();
    });

    it("does not offer approval controls to staff without the permission", async () => {
      mockStaff = { isStaff: true, permissions: ["refunds:crypto:request"] };
      renderPanel("approved");
      expect(await screen.findByText("Approved")).toBeInTheDocument();
      expect(mockUnsigned).not.toHaveBeenCalled();
      expect(screen.queryByLabelText("Transaction hash")).toBeNull();
    });
  });

  it("leaves approve and reject to staff who may approve refunds", async () => {
    mockGetDest.mockResolvedValue({ payment_id: 7, has_evidence: true });
    mockList.mockResolvedValue([
      {
        id: 1,
        payment_id: 7,
        status: "requested",
        amount_base_units: 1_000_000,
        created_at: new Date().toISOString(),
      },
    ]);
    // A USDC payment from another chain is refunded here as well.
    const element = (
      <CryptoRefundPanel
        businessId={9}
        billId={3}
        payment={{ ...payment, payment_method: "cross_chain" }}
        onRefresh={jest.fn()}
      />
    );
    try {
      mockStaff = { isStaff: true, permissions: ["refunds:crypto:request"] };
      const { unmount } = render(element);
      expect(await screen.findByText("Requested")).toBeInTheDocument();
      expect(screen.queryByText("Approve")).toBeNull();
      expect(screen.queryByText("Reject")).toBeNull();
      unmount();
      mockStaff.permissions = [
        "refunds:crypto:request",
        "refunds:crypto:approve",
      ];
      render(element);
      expect(await screen.findByText("Approve")).toBeInTheDocument();
    } finally {
      mockStaff = { isStaff: false, permissions: [] };
    }
  });

  it("offers a retry when refunds fail to load", async () => {
    mockGetDest.mockResolvedValue({
      payment_id: 7,
      has_evidence: false,
      manual_support_required: true,
    });
    mockList.mockRejectedValueOnce(new Error("offline")).mockResolvedValue([]);
    render(
      <CryptoRefundPanel
        businessId={9}
        billId={3}
        payment={payment}
        onRefresh={jest.fn()}
      />,
    );
    expect(await screen.findByText("Load failed")).toBeInTheDocument();
    await userEvent.click(screen.getByText("billManager.emptyState.listLoadRetry"));
    await waitFor(() =>
      expect(screen.queryByText("Load failed")).not.toBeInTheDocument(),
    );
  });
});
