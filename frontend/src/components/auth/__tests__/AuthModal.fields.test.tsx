/** @jest-environment jsdom */
import { act, fireEvent, render, screen } from "@testing-library/react";

const mockRegister = jest.fn();
jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({ refreshStaffData: jest.fn(), refreshSession: jest.fn() }),
}));
jest.mock("next/navigation", () => ({
  useRouter: () => ({ push: jest.fn(), refresh: jest.fn() }),
}));
jest.mock("@/api/auth", () => ({
  authAPI: { register: (...args: unknown[]) => mockRegister(...args) },
}));
jest.mock("@/api/tools/instance", () => ({
  axiosInstance: { get: () => new Promise(() => {}) },
}));
jest.mock("@/components/staff/StaffLogin", () => ({
  __esModule: true,
  default: () => null,
}));

import { AuthModal } from "../AuthModal";
import { parseInstanceInfo } from "@/lib/instance/instanceInfo";
import {
  resetInstanceCacheForTests,
  setInstanceForTests,
} from "@/hooks/useInstance";

afterEach(() => resetInstanceCacheForTests());

async function renderSignUp(mode = "open") {
  setInstanceForTests(parseInstanceInfo({ registration_mode: mode, features: {} }));
  await act(async () => {
    render(<AuthModal isOpen onClose={jest.fn()} defaultTab="signup" revealInvite />);
  });
  return document.querySelector("form")!;
}

it("names every missing field itself instead of leaving it to the browser", async () => {
  const form = await renderSignUp("invite");
  expect(form.noValidate).toBe(true);
  fireEvent.submit(form);

  expect(screen.getByText("Enter your name.")).toBeInTheDocument();
  expect(screen.getByText("Enter your email.")).toBeInTheDocument();
  expect(screen.getByText("Enter your password.")).toBeInTheDocument();
  expect(screen.getByRole("textbox", { name: /name/i })).toHaveFocus();
  expect(mockRegister).not.toHaveBeenCalled();
});

it("points at a malformed address and clears the message on typing", async () => {
  const form = await renderSignUp();
  const email = screen.getByRole("textbox", { name: /email/i });
  fireEvent.change(email, { target: { value: "ana@" } });
  fireEvent.submit(form);
  expect(screen.getByText(/Enter a valid email/)).toBeInTheDocument();
  fireEvent.change(email, { target: { value: "ana@example.com" } });
  expect(screen.queryByText(/Enter a valid email/)).toBeNull();
});

it("has one named close button with a 44 px target", async () => {
  await renderSignUp();
  const close = screen
    .getAllByRole("button", { name: /close/i })
    .filter((button) => button.className.includes("top-1.5"));
  expect(close).toHaveLength(1);
  expect(close[0]).toHaveClass("h-11", "w-11");
});
