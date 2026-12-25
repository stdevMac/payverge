/** @jest-environment jsdom */
import { render } from "@testing-library/react";

const mockSuppress = jest.fn();
jest.mock("@/contexts/CookieConsentContext", () => ({
  useSuppressCookieBanner: (active: boolean) => mockSuppress(active),
}));
jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({ refreshStaffData: jest.fn(), refreshSession: jest.fn() }),
}));
jest.mock("next/navigation", () => ({
  useRouter: () => ({ push: jest.fn(), refresh: jest.fn() }),
}));
jest.mock("@/api/auth", () => ({ authAPI: {} }));
jest.mock("@/api/tools/instance", () => ({
  axiosInstance: { get: () => new Promise(() => {}) },
}));
jest.mock("@/components/staff/StaffLogin", () => ({
  __esModule: true,
  default: () => null,
}));

import { AuthModal } from "../AuthModal";

// Tapping the banner counts as a tap outside the dialog, which closed it and
// lost the text.
it("asks the cookie banner to step aside while the dialog is open", () => {
  const { rerender } = render(<AuthModal isOpen={false} onClose={jest.fn()} />);
  expect(mockSuppress).toHaveBeenLastCalledWith(false);
  rerender(<AuthModal isOpen onClose={jest.fn()} />);
  expect(mockSuppress).toHaveBeenLastCalledWith(true);
});
