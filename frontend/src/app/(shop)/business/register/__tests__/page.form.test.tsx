/** @jest-environment jsdom */
import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { REGISTRATION_DRAFT_STORAGE_KEY } from "../_registrationDraft";

if (typeof globalThis.ResizeObserver === "undefined") {
  globalThis.ResizeObserver = class {
    observe() {}
    unobserve() {}
    disconnect() {}
  } as unknown as typeof ResizeObserver;
}

const mockRouter = { replace: jest.fn(), back: jest.fn(), push: jest.fn() };
let mockSearchParams = new URLSearchParams();
jest.mock("next/navigation", () => ({
  useRouter: () => mockRouter,
  useSearchParams: () => mockSearchParams,
}));
jest.mock("wagmi", () => ({
  useAccount: () => ({ address: undefined, isConnected: false }),
}));

const signedOut = {
  isOAuthUser: false,
  isWeb3User: false,
  oauthData: null as { email: string; userId: string } | null,
  isLoading: false,
  isInitialized: true,
};
const signedIn = {
  ...signedOut,
  isOAuthUser: true,
  oauthData: { email: "ana@example.com", userId: "u1" },
};
let mockAuth: typeof signedOut = signedIn;
jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => mockAuth,
}));

let mockUser: { username: string; email: string } | null = null;
jest.mock("@/store/useUserStore", () => ({
  useUserStore: Object.assign(() => ({ user: mockUser }), {
    getState: () => ({ setUser: jest.fn() }),
  }),
}));
jest.mock("@/hooks/useAnalytics", () => ({
  usePageTracking: () => undefined,
  useClickTracking: () => jest.fn(),
}));
jest.mock("@/api/users/profile", () => ({ getUserProfile: jest.fn() }));
jest.mock("@/lib/analytics/activationEvents", () => ({
  safeActivationToken: (value: string) => value,
  trackOptionalActivationEvent: jest.fn().mockResolvedValue(undefined),
}));

const mockCreate = jest.fn();
const mockList = jest.fn();
jest.mock("@/api/business", () => ({
  createBusiness: (...args: unknown[]) => mockCreate(...args),
  getMyBusinesses: () => mockList(),
}));

const mockModal = jest.fn();
jest.mock("@/components/auth/AuthModal", () => ({
  AuthModal: (props: Record<string, unknown>) => {
    mockModal(props);
    return null;
  },
}));
const modal = () =>
  mockModal.mock.calls.at(-1)![0] as {
    isOpen: boolean;
    defaultTab: string;
    revealInvite?: boolean;
    onClose: () => void;
    onSuccess: () => void;
  };

import { parseInstanceInfo } from "@/lib/instance/instanceInfo";
import {
  resetInstanceCacheForTests,
  setInstanceForTests,
} from "@/hooks/useInstance";
import BusinessRegisterPage from "../page";

const mode = (registration_mode: string) =>
  setInstanceForTests(parseInstanceInfo({ registration_mode, features: {} }));

function device(timeZone: string) {
  jest
    .spyOn(Intl.DateTimeFormat.prototype, "resolvedOptions")
    .mockReturnValue({ timeZone } as Intl.ResolvedDateTimeFormatOptions);
}

const draft = (fields: Record<string, unknown>) =>
  localStorage.setItem(REGISTRATION_DRAFT_STORAGE_KEY, JSON.stringify(fields));

async function renderPage() {
  let view!: ReturnType<typeof render>;
  await act(async () => {
    view = render(<BusinessRegisterPage />);
  });
  return view;
}

const nameField = () => screen.getByRole("textbox", { name: /Restaurant name/ });
const cta = () => screen.getByTestId("register-primary-cta");

beforeEach(() => {
  jest.clearAllMocks();
  mockAuth = signedIn;
  mockUser = { username: "Ana Ruiz", email: "ana@example.com" };
  mockSearchParams = new URLSearchParams();
  mockList.mockResolvedValue([]);
  mockCreate.mockResolvedValue({ id: 7, business_id: "cafe" });
  localStorage.clear();
  sessionStorage.clear();
  device("America/Argentina/Cordoba");
  mode("open");
});
afterEach(() => {
  jest.restoreAllMocks();
  resetInstanceCacheForTests();
});

describe("signed in", () => {
  it("asks for three things at most, with nothing picked for the type", async () => {
    await renderPage();
    expect(screen.queryByText(/Step 1/)).toBeNull();
    const required = Array.from(
      document.querySelectorAll<HTMLInputElement>("form input"),
    ).filter(
      (input) =>
        input.required || input.getAttribute("aria-required") === "true",
    );
    // The type is one question, whatever the number of chips.
    expect(new Set(required.map((i) => i.name || i.id)).size).toBeLessThanOrEqual(3);
    expect(screen.getAllByRole("radio").some((r) => (r as HTMLInputElement).checked)).toBe(false);
    expect(screen.getByText("Ana Ruiz · ana@example.com")).toBeInTheDocument();
  });

  it("creates from the keyboard, with the device's zone and the account's contact", async () => {
    const user = userEvent.setup();
    await renderPage();
    await user.click(screen.getByRole("radio", { name: "Restaurant" }));
    await user.type(nameField(), "Bodegón{Enter}");

    await waitFor(() => expect(mockCreate).toHaveBeenCalledTimes(1));
    expect(mockCreate.mock.calls[0][0]).toMatchObject({
      name: "Bodegón",
      business_type: "restaurant",
      owner_name: "Ana Ruiz",
      email: "ana@example.com",
      default_currency: "ARS",
      timezone: "America/Argentina/Cordoba",
      address: { country: "AR" },
    });
    expect(mockRouter.push).toHaveBeenCalledTimes(1);
  });

  it("sends the menu language of the country, or the one picked by hand", async () => {
    draft({ name: "Botequim", business_type: "bar", address: { country: "BR" } });
    await renderPage();
    fireEvent.click(cta());
    await waitFor(() => expect(mockCreate).toHaveBeenCalledTimes(1));
    expect(mockCreate.mock.calls[0][0]).toMatchObject({
      default_language: "pt",
      source_language: "pt",
    });
  });

  it("keeps a menu language picked by hand, also over a sign-in", async () => {
    draft({ name: "Botequim", business_type: "bar", address: { country: "BR" } });
    const view = await renderPage();
    fireEvent.change(
      document.querySelector("select:has(option[value='pt'])")!,
      { target: { value: "fr" } },
    );
    view.unmount();
    await renderPage();
    fireEvent.click(cta());
    await waitFor(() => expect(mockCreate).toHaveBeenCalledTimes(1));
    expect(mockCreate.mock.calls[0][0]).toMatchObject({
      default_language: "fr",
      source_language: "fr",
    });
  });

  it("keeps the button pressable and leads to the first missing field", async () => {
    await renderPage();
    expect(cta()).toBeEnabled();
    fireEvent.click(cta());
    expect(nameField()).toHaveFocus();
    expect(screen.getByText("Enter your restaurant's name.")).toBeInTheDocument();
    expect(screen.getByText("Choose the closest one.")).toBeInTheDocument();

    fireEvent.change(nameField(), { target: { value: "Bodegón" } });
    fireEvent.click(cta());
    expect(screen.getAllByRole("radio")[0]).toHaveFocus();
    expect(mockCreate).not.toHaveBeenCalled();
  });

  it("does not let the account overwrite a draft", async () => {
    draft({
      name: "Bodegón",
      owner_name: "Beto",
      email: "beto@example.com",
      business_type: "bar",
      address: { country: "UY" },
    });
    await renderPage();
    expect(nameField()).toHaveValue("Bodegón");
    expect(screen.getByRole("radio", { name: "Bar" })).toBeChecked();
    expect(screen.getByText("Beto · beto@example.com")).toBeInTheDocument();
  });

  it("lets the contact details be edited, and cleared", async () => {
    await renderPage();
    fireEvent.click(screen.getByRole("button", { name: "Edit" }));
    const email = screen.getByRole("textbox", { name: /Contact email/ });
    expect(email).toHaveValue("ana@example.com");
    fireEvent.change(email, { target: { value: "" } });
    expect(email).toHaveValue("");
    fireEvent.change(email, { target: { value: "bar@example.com" } });
    expect(email).toHaveValue("bar@example.com");
  });

  it("keeps the form while creating, creates once, and explains a failure by the button", async () => {
    draft({ name: "Bodegón", business_type: "bar", address: { country: "AR" } });
    let fail!: (error: Error) => void;
    mockCreate.mockReturnValueOnce(
      new Promise((_, reject) => {
        fail = reject;
      }),
    );
    await renderPage();
    fireEvent.click(cta());
    fireEvent.click(cta());
    fireEvent.submit(document.querySelector("form")!);
    expect(mockCreate).toHaveBeenCalledTimes(1);
    expect(nameField()).toHaveValue("Bodegón");
    expect(cta()).toHaveTextContent("Creating Bodegón...");

    await act(async () => fail(new Error("offline")));
    const alert = screen.getByRole("alert");
    expect(alert).toHaveFocus();
    expect(cta()).toBeEnabled();

    fireEvent.click(cta());
    await waitFor(() => expect(mockCreate).toHaveBeenCalledTimes(2));
    // Same details, same key: the server can tell it is the same restaurant.
    expect(mockCreate.mock.calls[1][1]).toEqual(mockCreate.mock.calls[0][1]);
  });

  it("gives Guatemala its own time and says prices will be in dollars", async () => {
    device("America/Guatemala");
    draft({ name: "Comal", business_type: "restaurant" });
    await renderPage();
    const hint = screen.getByTestId("register-place-hint");
    expect(hint).toHaveTextContent(
      "We don't support Guatemalan quetzals (GTQ) yet, so prices will be in US dollars.",
    );
    expect(hint).toHaveTextContent("Guatemala time");
    fireEvent.click(cta());
    await waitFor(() => expect(mockCreate).toHaveBeenCalled());
    expect(mockCreate.mock.calls[0][0]).toMatchObject({
      default_currency: "USD",
      timezone: "America/Guatemala",
    });
  });

  it("does not count the demo restaurant as having one", async () => {
    mockList.mockResolvedValue([{ id: 1, business_id: "demo", is_demo: true }]);
    await renderPage();
    expect(mockRouter.replace).not.toHaveBeenCalled();

    mockList.mockResolvedValue([
      { id: 1, business_id: "demo", is_demo: true },
      { id: 2, business_id: "mine" },
    ]);
    await renderPage();
    expect(mockRouter.replace).toHaveBeenCalledWith("/business/mine/dashboard");
  });

  describe("when the list of restaurants cannot be loaded", () => {
    beforeEach(() => {
      draft({ name: "Bodegón", business_type: "bar", address: { country: "AR" } });
      mockList.mockRejectedValue(new Error("offline"));
    });
    const alertText = /couldn't check whether you already have a restaurant/i;

    it("creates nothing and offers to try again", async () => {
      await renderPage();
      expect(await screen.findByRole("alert")).toHaveTextContent(alertText);
      fireEvent.click(cta());
      await waitFor(() => expect(mockList).toHaveBeenCalledTimes(2));
      expect(await screen.findByRole("alert")).toHaveTextContent(alertText);
      expect(cta()).toBeEnabled();
      expect(mockCreate).not.toHaveBeenCalled();
    });

    it("creates once the check gets through", async () => {
      await renderPage();
      await screen.findByRole("alert");
      mockList.mockResolvedValue([]);
      fireEvent.click(cta());
      await waitFor(() => expect(mockCreate).toHaveBeenCalledTimes(1));
      expect(screen.queryByText(alertText)).toBeNull();
    });

    it("opens the restaurant it finds on retry", async () => {
      await renderPage();
      mockList.mockResolvedValue([{ id: 2, business_id: "mine" }]);
      fireEvent.click(await screen.findByRole("button", { name: "Try again" }));
      await waitFor(() =>
        expect(mockRouter.replace).toHaveBeenCalledWith(
          "/business/mine/dashboard",
        ),
      );
      expect(mockCreate).not.toHaveBeenCalled();
    });
  });

  it("does not create before the list of restaurants has answered", async () => {
    draft({ name: "Bodegón", business_type: "bar", address: { country: "AR" } });
    let answer!: (list: unknown[]) => void;
    mockList.mockReturnValue(new Promise((resolve) => (answer = resolve)));
    await renderPage();
    fireEvent.click(cta());
    expect(mockCreate).not.toHaveBeenCalled();
    await act(async () => answer([]));
    expect(mockCreate).toHaveBeenCalledTimes(1);
  });

  it("asks for one more press after coming back from Google", async () => {
    draft({ name: "Bodegón", business_type: "bar", address: { country: "AR" } });
    sessionStorage.setItem("payverge_register_awaiting_account", "1");
    await renderPage();
    expect(
      screen.getByText(/You're signed in as ana@example\.com/),
    ).toBeInTheDocument();
    expect(cta()).toHaveFocus();
    expect(mockCreate).not.toHaveBeenCalled();
  });
});

describe("signed out", () => {
  beforeEach(() => {
    mockAuth = signedOut;
    mockUser = null;
    draft({ name: "Bodegón", business_type: "bar", address: { country: "AR" } });
  });

  it("creates the restaurant right after the account it asked for", async () => {
    const view = await renderPage();
    expect(cta()).toHaveTextContent("Create your account");
    fireEvent.click(cta());
    expect(modal()).toMatchObject({ isOpen: true, defaultTab: "signup" });
    expect(mockCreate).not.toHaveBeenCalled();

    await act(async () => modal().onSuccess());
    expect(mockCreate).not.toHaveBeenCalled();
    mockAuth = signedIn;
    mockUser = { username: "Ana Ruiz", email: "ana@example.com" };
    await act(async () => view.rerender(<BusinessRegisterPage />));
    expect(mockCreate).toHaveBeenCalledTimes(1);
    expect(mockCreate.mock.calls[0][0]).toMatchObject({ owner_name: "Ana Ruiz" });
  });

  it("opens the restaurant an account already has instead of adding one", async () => {
    mockAuth = signedOut;
    mockList.mockResolvedValue([{ id: 3, business_id: "luna", is_demo: false }]);
    draft({ name: "Luna", business_type: "restaurant", address: { country: "AR" } });
    const view = await renderPage();
    fireEvent.click(cta());
    mockAuth = signedIn;
    await act(async () => {
      modal().onSuccess();
      view.rerender(<BusinessRegisterPage />);
    });
    await waitFor(() => expect(mockRouter.replace).toHaveBeenCalled());
    expect(mockCreate).not.toHaveBeenCalled();
  });

  it("only signs in from the link, without creating anything", async () => {
    const view = await renderPage();
    fireEvent.click(
      screen.getByRole("button", { name: "I already have an account" }),
    );
    expect(modal()).toMatchObject({ isOpen: true, defaultTab: "signin" });
    await act(async () => modal().onSuccess());
    mockAuth = signedIn;
    mockUser = { username: "Ana Ruiz", email: "ana@example.com" };
    await act(async () => view.rerender(<BusinessRegisterPage />));
    expect(mockCreate).not.toHaveBeenCalled();
    expect(cta()).toHaveTextContent("Create my restaurant");
  });

  it("waits for the session when pressed early", async () => {
    mockAuth = { ...signedOut, isInitialized: false };
    const view = await renderPage();
    fireEvent.click(cta());
    expect(modal().isOpen).toBe(false);
    mockAuth = signedOut;
    await act(async () => view.rerender(<BusinessRegisterPage />));
    expect(modal().isOpen).toBe(true);
  });

  it("says sign-up is by invitation before the form", async () => {
    mode("invite");
    await renderPage();
    expect(
      screen.getByRole("heading", { name: "Sign-up is by invitation" }),
    ).toBeInTheDocument();
    expect(document.querySelector("form")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "I have an invite code" }));
    expect(modal()).toMatchObject({
      isOpen: true,
      defaultTab: "signup",
      revealInvite: true,
    });
  });

  it("opens the form for an invite link", async () => {
    mode("invite");
    mockSearchParams = new URLSearchParams("invite_code=abc");
    await renderPage();
    expect(nameField()).toBeInTheDocument();
  });

  it("says sign-ups are closed, even with an invite link", async () => {
    mode("closed");
    mockSearchParams = new URLSearchParams("invite_code=abc");
    await renderPage();
    expect(
      screen.getByRole("heading", { name: "Sign-ups are closed" }),
    ).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "I have an invite code" })).toBeNull();
  });
});
