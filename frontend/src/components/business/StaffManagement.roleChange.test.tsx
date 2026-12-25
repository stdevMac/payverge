/** @jest-environment jsdom */
/** After a role change the person is signed out: offer the way back in. */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import StaffManagement from "./StaffManagement";
import * as StaffAPI from "../../api/staff";
import {
  resetInstanceCacheForTests,
  setInstanceForTests,
} from "@/hooks/useInstance";
import { parseInstanceInfo } from "@/lib/instance/instanceInfo";

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }),
  getTranslation: (key: string) => key,
}));
jest.mock("react-hot-toast", () => ({
  toast: { success: jest.fn(), error: jest.fn() },
}));
jest.mock("../../api/staff", () => ({
  getBusinessStaff: jest.fn(),
  createStaffSignInLink: jest.fn(),
}));
jest.mock("@/api/positions", () => ({
  positionsApi: { list: jest.fn().mockResolvedValue([]) },
}));
jest.mock("@/hooks/useBusinessAccess", () => ({
  useBusinessAccess: () => ({ hasAccess: true, loading: false }),
}));
jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({ isStaffUser: false }),
}));
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => ({ permissions: [], rolePermissions: [] }),
}));
jest.mock("./schedule/LiveFloorBoard", () => ({
  __esModule: true,
  default: () => null,
}));
jest.mock("../staff/StaffRoleManagement", () => ({
  __esModule: true,
  default: ({ onRoleChanged }: { onRoleChanged: () => void }) => (
    <button onClick={onRoleChanged}>role saved</button>
  ),
}));

const create = StaffAPI.createStaffSignInLink as jest.Mock;

async function changeRole(features: Record<string, boolean>) {
  setInstanceForTests(
    parseInstanceInfo({ registration_mode: "invite", features }),
  );
  render(
    <QueryClientProvider client={new QueryClient()}>
      <StaffManagement businessId="42" />
    </QueryClientProvider>,
  );
  fireEvent.click(await screen.findByRole("button", { name: /table\.manage/ }));
  fireEvent.click(await screen.findByText("role saved"));
}

beforeEach(() => {
  jest.clearAllMocks();
  (StaffAPI.getBusinessStaff as jest.Mock).mockResolvedValue({
    staff: [
      {
        id: 7,
        name: "Dana",
        email: "dana@x.com",
        role: "server",
        business_id: 42,
        is_active: true,
        created_at: "2026-07-01T00:00:00Z",
        updated_at: "",
      },
    ],
    pending_invitations: [],
  });
  create.mockResolvedValue({
    staff_id: 7,
    sign_in_url: "https://pos.example/staff/login#staff_sign_in=1.t",
    expires_at: "2026-07-01T01:00:00Z",
    expires_in_minutes: 60,
  });
});
afterEach(() => resetInstanceCacheForTests());

it("offers a new sign-in link when nothing else lets the person back in", async () => {
  await changeRole({ email: false, google_oauth: false });
  fireEvent.click(
    await screen.findByRole("button", { name: /signInLink\.offerButton/ }),
  );
  await waitFor(() => expect(create).toHaveBeenCalledWith("42", 7));
  expect(
    await screen.findByDisplayValue(/staff_sign_in=1\.t/),
  ).toBeInTheDocument();
});

it("offers nothing when the person can ask for a code", async () => {
  await changeRole({ email: true, google_oauth: false });
  expect(screen.queryByRole("button", { name: /offerButton/ })).toBeNull();
  expect(create).not.toHaveBeenCalled();
});
