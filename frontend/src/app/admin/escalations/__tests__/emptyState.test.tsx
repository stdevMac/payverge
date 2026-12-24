/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import AdminEscalationsPage from "../page";
import { getAdminEscalations, patchEscalation } from "@/api/adminEscalations";

jest.mock("@/api/adminEscalations", () => ({
  getAdminEscalations: jest.fn(),
  patchEscalation: jest.fn(),
  parseEscalationTranscriptTarget: jest.fn(),
  ESCALATION_STATUSES: ["open", "in_progress", "resolved", "closed"],
}));

jest.mock("@/components/admin/primitives", () => ({
  AdminPageFrame: ({ children }: { children: React.ReactNode }) => (
    <div>{children}</div>
  ),
  OpsTranscriptModal: () => null,
  formatAdminDate: (d: string) => d,
}));

jest.mock("@/utils/apiError", () => ({
  apiErrorDetail: () => "error",
}));

describe("AdminEscalationsPage empty state (Task 33)", () => {
  it("renders EmptyState for zero escalations", async () => {
    (getAdminEscalations as jest.Mock).mockResolvedValue({
      escalations: [],
      total: 0,
    });
    render(<AdminEscalationsPage />);
    await waitFor(() => {
      expect(screen.getByTestId("admin-escalations-empty")).toBeInTheDocument();
    });
    expect(
      screen.getByRole("heading", { name: /no escalations raised yet/i }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("table")).not.toBeInTheDocument();
  });
});

describe("AdminEscalationsPage failures", () => {
  it("does not claim there are no escalations when the load failed", async () => {
    (getAdminEscalations as jest.Mock).mockRejectedValue(new Error("offline"));
    render(<AdminEscalationsPage />);
    expect(await screen.findByText("error")).toBeInTheDocument();
    expect(screen.queryByTestId("admin-escalations-empty")).toBeNull();
  });

  it("shows a failed save inside the dialog", async () => {
    (getAdminEscalations as jest.Mock).mockResolvedValue({
      escalations: [
        { id: 1, source: "ops", issue: "Printer", status: "open" },
      ],
      total: 1,
    });
    (patchEscalation as jest.Mock).mockRejectedValue(new Error("refused"));
    render(<AdminEscalationsPage />);
    fireEvent.click(
      await screen.findByRole("button", { name: "Update escalation" }),
    );
    fireEvent.click(await screen.findByRole("button", { name: "Save" }));
    const alert = await screen.findByRole("alert");
    expect(alert.closest('[role="dialog"]')).toContainElement(
      screen.getByRole("button", { name: "Save" }),
    );
  });
});
