/** @jest-environment jsdom */
import React from "react";
import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";

import BusinessSettings from "@/components/business/BusinessSettings";
import { businessApi } from "@/api/business";

const mockShowSuccess = jest.fn();
const mockShowError = jest.fn();
let mockSection = "profile";
let mockSetSection: (next: string) => void = () => {};

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }),
  getTranslation: jest.requireActual("@/i18n/getTranslation").getTranslation,
}));
jest.mock("@/contexts/ToastContext", () => ({
  useToast: () => ({ showSuccess: mockShowSuccess, showError: mockShowError }),
}));
jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({ isStaffUser: false }),
}));
jest.mock("@/hooks/useBusinessAccess", () => ({
  useBusinessAccess: () => ({
    hasAccess: true,
    isSuspended: false,
    loading: false,
  }),
}));
jest.mock("@/hooks/useUrlState", () => ({
  useUrlState: () => {
    const react = jest.requireActual("react") as typeof import("react");
    const [value, setValue] = react.useState(mockSection);
    mockSetSection = setValue;
    return [value, setValue];
  },
}));
jest.mock("@/api/business", () => ({
  businessApi: { getBusiness: jest.fn(), updateBusiness: jest.fn() },
}));
jest.mock("next/navigation", () => ({
  useRouter: () => ({ push: jest.fn() }),
  useParams: () => ({}),
  useSearchParams: () => new URLSearchParams(),
  usePathname: () => "/business/1/dashboard",
}));
// The lazy sub-tabs become plain inputs bound to the shared profile.
jest.mock("next/dynamic", () => ({
  __esModule: true,
  default: () =>
    function LazyTab({
      profile,
      handleInputChange,
    }: {
      profile?: Record<string, string>;
      handleInputChange?: (field: string, value: unknown) => void;
    }) {
      if (!profile || !handleInputChange) return null;
      return (
        <>
          {["settlement_address", "tipping_address"].map((field) => (
            <input
              key={field}
              aria-label={field}
              value={profile[field]}
              onChange={(e) => handleInputChange(field, e.target.value)}
            />
          ))}
          <button onClick={() => handleInputChange("tax_rate", 21)}>
            tax 21
          </button>
        </>
      );
    },
}));
jest.mock("@/components/business/CurrencySettings", () => {
  const r = jest.requireActual("react") as typeof import("react");
  return {
    __esModule: true,
    default: r.forwardRef<
      unknown,
      { onDirtyChange?: (dirty: boolean) => void }
    >(({ onDirtyChange }, _ref) =>
      r.createElement(
        "button",
        { onClick: () => onDirtyChange?.(true) },
        "edit languages",
      ),
    ),
  };
});
jest.mock("@/components/business/SimpleImageUpload", () => ({
  __esModule: true,
  default: () => null,
}));
jest.mock("@/components/business/KitchenOrdersToggle", () => ({
  KitchenOrdersToggle: () => null,
}));

const getBusiness = businessApi.getBusiness as jest.Mock;
const updateBusiness = businessApi.updateBusiness as jest.Mock;
const SETTLEMENT = "0x1111111111111111111111111111111111111111";
const TIPPING = "0x2222222222222222222222222222222222222222";

const saveButton = () => screen.getByRole("button", { name: "Save changes" });
const goTo = (section: string) => act(() => mockSetSection(section));

beforeEach(() => {
  jest.clearAllMocks();
  mockSection = "profile";
  getBusiness.mockResolvedValue({
    name: "Demo",
    logo: "/media/logo.png",
    settlement_address: SETTLEMENT,
    tipping_address: TIPPING,
    tax_rate: 10,
  });
  updateBusiness.mockImplementation(async (_id, data) => ({
    settlement_address: data.clear_settlement_address ? "" : SETTLEMENT,
    tipping_address: data.clear_tipping_address ? "" : TIPPING,
    ...data,
  }));
});

describe("BusinessSettings saves", () => {
  it("does not save an empty business name", async () => {
    render(<BusinessSettings businessId={1} />);
    fireEvent.change(await screen.findByDisplayValue("Demo"), {
      target: { value: "  " },
    });
    expect(screen.getByText("Enter the business name.")).toBeInTheDocument();
    fireEvent.click(saveButton());
    await waitFor(() => expect(mockShowError).toHaveBeenCalled());
    expect(updateBusiness).not.toHaveBeenCalled();
  });

  it("keeps the other sub-tab's edits unsaved after a save", async () => {
    const onSaved = jest.fn();
    render(<BusinessSettings businessId={1} onSaved={onSaved} />);
    fireEvent.change(await screen.findByDisplayValue("Demo"), {
      target: { value: "Renamed" },
    });
    goTo("payments");
    // Save covers the open sub-tab only, so the pending rename is not offered.
    expect(saveButton()).toBeDisabled();
    fireEvent.click(screen.getByText("tax 21"));
    fireEvent.click(saveButton());
    await waitFor(() => expect(mockShowSuccess).toHaveBeenCalled());
    expect(updateBusiness.mock.calls[0][1]).toMatchObject({ tax_rate: 21 });
    expect(updateBusiness.mock.calls[0][1]).not.toHaveProperty("name");
    await waitFor(() => expect(saveButton()).toBeDisabled());
    // The dashboard around it loads the venue again.
    expect(onSaved).toHaveBeenCalledTimes(1);

    goTo("profile");
    expect(screen.getByDisplayValue("Renamed")).toBeInTheDocument();
    await waitFor(() => expect(saveButton()).toBeEnabled());
    fireEvent.click(saveButton());
    await waitFor(() => expect(updateBusiness).toHaveBeenCalledTimes(2));
    expect(updateBusiness.mock.calls[1][1]).toMatchObject({ name: "Renamed" });
  });

  it("clears a wallet after saying what happens to crypto payments", async () => {
    mockSection = "payments";
    render(<BusinessSettings businessId={1} />);
    fireEvent.change(await screen.findByLabelText("settlement_address"), {
      target: { value: "" },
    });
    fireEvent.click(saveButton());

    const dialog = await screen.findByRole("dialog");
    expect(dialog).toHaveTextContent(/no longer pay with crypto/i);
    expect(dialog).toHaveTextContent(SETTLEMENT);
    expect(updateBusiness).not.toHaveBeenCalled();
    fireEvent.click(
      within(dialog).getByRole("button", { name: "Save wallet change" }),
    );
    await waitFor(() => expect(updateBusiness).toHaveBeenCalled());
    const sent = updateBusiness.mock.calls[0][1];
    expect(sent).toMatchObject({ clear_settlement_address: true });
    // A blank wallet means "unchanged" to the API, and the other one is untouched.
    expect(sent).not.toHaveProperty("settlement_address");
    expect(sent).not.toHaveProperty("tipping_address");
    await waitFor(() =>
      expect(screen.getByLabelText("settlement_address")).toHaveValue(""),
    );
  });

  it("does not send wallets or the logo when they were not edited", async () => {
    // Loaded before the wallets and logo were set on another device.
    getBusiness.mockResolvedValue({ name: "Demo", tax_rate: 10 });
    mockSection = "payments";
    render(<BusinessSettings businessId={1} />);
    fireEvent.click(await screen.findByText("tax 21"));
    fireEvent.click(saveButton());
    await waitFor(() => expect(updateBusiness).toHaveBeenCalledTimes(1));
    expect(updateBusiness.mock.calls[0][1]).toEqual({ tax_rate: 21 });
    // The form then shows the wallets the server has.
    await waitFor(() =>
      expect(screen.getByLabelText("settlement_address")).toHaveValue(
        SETTLEMENT,
      ),
    );

    goTo("profile");
    fireEvent.change(screen.getByDisplayValue("Demo"), {
      target: { value: "Renamed" },
    });
    fireEvent.click(saveButton());
    await waitFor(() => expect(updateBusiness).toHaveBeenCalledTimes(2));
    expect(updateBusiness.mock.calls[1][1]).toEqual({ name: "Renamed" });
  });

  it("does not present a missing business type as Other", async () => {
    getBusiness.mockResolvedValue({ name: "Demo" });
    render(<BusinessSettings businessId={1} />);
    await screen.findByDisplayValue("Demo");
    expect(
      screen.getByRole("button", { name: /Business type/i }),
    ).not.toHaveTextContent("Other");
  });

  it("offers Save for an invalid wallet and explains the refusal", async () => {
    mockSection = "payments";
    render(<BusinessSettings businessId={1} />);
    fireEvent.change(await screen.findByLabelText("settlement_address"), {
      target: { value: TIPPING },
    });
    await waitFor(() => expect(saveButton()).toBeEnabled());
    fireEvent.click(saveButton());
    expect(mockShowError).toHaveBeenCalledWith(
      expect.any(String),
      expect.stringMatching(/tip wallet must be different/i),
      expect.any(Number),
    );
    expect(updateBusiness).not.toHaveBeenCalled();
  });

  it("shows a retry instead of a blank form when the profile fails to load", async () => {
    getBusiness.mockRejectedValueOnce(new Error("down"));
    render(<BusinessSettings businessId={1} />);
    const retry = await screen.findByRole("button", { name: "Retry loading" });
    expect(saveButton()).toBeDisabled();
    fireEvent.click(retry);
    expect(await screen.findByDisplayValue("Demo")).toBeInTheDocument();
  });

  it("asks before leaving Currency & Languages with unsaved edits", async () => {
    mockSection = "localization";
    render(<BusinessSettings businessId={1} />);
    fireEvent.click(await screen.findByText("edit languages"));
    const profileTab = () =>
      screen.getAllByRole("tab", { name: /Profile & Contact/ })[0];
    fireEvent.click(profileTab());
    const dialog = await screen.findByRole("dialog");
    expect(screen.getByText("edit languages")).toBeInTheDocument();
    fireEvent.click(
      within(dialog).getByRole("button", { name: "Discard changes" }),
    );
    expect(await screen.findByDisplayValue("Demo")).toBeInTheDocument();
  });

  it("keeps a payout address typed while the save ran", async () => {
    mockSection = "payments";
    let finish!: (v: unknown) => void;
    updateBusiness.mockReturnValueOnce(new Promise((resolve) => (finish = resolve)));
    render(<BusinessSettings businessId={1} />);
    fireEvent.click(await screen.findByRole("button", { name: "tax 21" }));
    fireEvent.click(saveButton());
    const next = "0x3333333333333333333333333333333333333333";
    fireEvent.change(screen.getByLabelText("tipping_address"), { target: { value: next } });
    await act(async () =>
      finish({ settlement_address: SETTLEMENT, tipping_address: TIPPING }),
    );
    expect(screen.getByLabelText("tipping_address")).toHaveValue(next);
    expect(screen.getByLabelText("settlement_address")).toHaveValue(SETTLEMENT);
    expect(saveButton()).toBeEnabled();
  });
});
