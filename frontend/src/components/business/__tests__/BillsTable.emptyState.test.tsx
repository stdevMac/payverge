/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen } from "@testing-library/react";

const mockPush = jest.fn();
jest.mock("next/navigation", () => ({
  useRouter: () => ({ push: mockPush }),
  usePathname: () => "/business/1/dashboard",
}));
let mockStaff = { isStaff: false, permissions: [] as string[] };
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => mockStaff,
}));
jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({ isStaffUser: mockStaff.isStaff }),
}));

import { BillsTable } from "../BillsTable";

const renderEmpty = () =>
  render(
    <BillsTable
      bills={[]}
      isActive
      actionLoading={null}
      onViewBill={jest.fn()}
      onCloseBill={jest.fn()}
      onCreateBill={jest.fn()}
      onResetFilters={jest.fn()}
      tString={(key: string) => key}
    />,
  );

it("offers the table QR next to Create bill", () => {
  mockStaff = { isStaff: false, permissions: [] };
  renderEmpty();
  expect(screen.getByText("buttons.createBill")).toBeInTheDocument();
  fireEvent.click(screen.getByText("empty.previewTablesAction"));
  expect(mockPush).toHaveBeenCalledWith("/business/1/dashboard?tab=tables");
});

it("does not send staff to a tab they cannot open", () => {
  mockStaff = { isStaff: true, permissions: ["bills:read"] };
  renderEmpty();
  expect(screen.queryByText("empty.previewTablesAction")).toBeNull();
});
