/** @jest-environment jsdom */
// West of UTC, where a UTC-midnight birthday is still the day before.
process.env.TZ = "America/New_York";
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import CustomerProfile from "./CustomerProfile";
import { crmAPI } from "@/api/crm";
import toast from "react-hot-toast";

jest.mock("@/api/crm", () => ({
  crmAPI: {
    getBusinesses: jest.fn().mockResolvedValue([]),
    updateProfile: jest.fn(),
    updatePreferences: jest.fn(),
    deleteAccount: jest.fn(),
  },
}));

jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { success: jest.fn(), error: jest.fn() },
}));

jest.mock("@/api/currency", () => ({
  formatCurrency: (n: number) => `$${n.toFixed(2)}`,
}));

const mockRefreshCustomer = jest.fn();
const mockLogout = jest.fn();
// Stable identity so CustomerProfile's [customer] effect doesn't re-fire every
// render (which would loop setFormData -> "Maximum update depth exceeded").
const mockCustomer = {
  id: 1,
  name: "Ada",
  email: "ada@example.com",
  phone: "",
  birthday: "",
  preferences: {},
};
jest.mock("@/contexts/CustomerAuthContext", () => ({
  useCustomerAuth: () => ({
    customer: mockCustomer,
    loading: false,
    refreshCustomer: mockRefreshCustomer,
    logout: mockLogout,
  }),
}));

// The diner's selected storefront locale, mutable per-test (mock-prefixed for
// jest's factory hoisting) so we can prove money follows it.
let mockProfileLocale = "en";

// Identity-ish t: echo the leaf so we can drive the UI by stable strings.
jest.mock("@/i18n/GuestTranslationProvider", () => ({
  useGuestTranslation: () => ({
    t: (key: string) => key.replace(/^customerProfile\./, ""),
    currentLanguage: mockProfileLocale,
  }),
}));

// Lightweight NextUI stand-ins.
jest.mock("@nextui-org/react", () => {
  const Passthrough = ({ children }: { children?: React.ReactNode }) => (
    <div>{children}</div>
  );
  return {
    Card: Passthrough,
    CardBody: Passthrough,
    CardHeader: Passthrough,
    Chip: Passthrough,
    Switch: ({
      "aria-label": label,
      isSelected,
      onValueChange,
    }: {
      "aria-label"?: string;
      isSelected?: boolean;
      onValueChange?: (v: boolean) => void;
    }) => (
      <input
        type="checkbox"
        aria-label={label}
        checked={!!isSelected}
        onChange={(e) => onValueChange?.(e.target.checked)}
      />
    ),
    Avatar: () => <div />,
    Modal: ({
      children,
      isOpen,
    }: {
      children: React.ReactNode;
      isOpen: boolean;
    }) => (isOpen ? <div>{children}</div> : null),
    ModalContent: Passthrough,
    ModalHeader: Passthrough,
    ModalBody: Passthrough,
    ModalFooter: Passthrough,
    Spinner: () => <div />,
    Input: ({
      label,
      value,
      onValueChange,
    }: {
      label: string;
      value: string;
      onValueChange?: (v: string) => void;
    }) => (
      <input
        aria-label={label}
        value={value}
        onChange={(e) => onValueChange?.(e.target.value)}
      />
    ),
    Button: ({
      children,
      onPress,
      isLoading,
    }: {
      children: React.ReactNode;
      onPress?: () => void;
      isLoading?: boolean;
    }) => (
      <button type="button" disabled={isLoading} onClick={onPress}>
        {children}
      </button>
    ),
  };
});

describe("CustomerProfile silent-failure handling", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    mockProfileLocale = "en";
  });

  // The edit toggle is an icon-only button (no text). It's the 2nd icon button
  // in the header (settings is 1st). Click it to reveal the edit form.
  function enterEditMode() {
    const buttons = screen.getAllByRole("button");
    // settings, edit, then delete card button — edit is index 1.
    fireEvent.click(buttons[1]);
  }

  it("signs the guest out and returns them to their table", async () => {
    mockLogout.mockResolvedValue(undefined);
    render(<CustomerProfile signOutPath="/t/T1" />);
    fireEvent.click(await screen.findByRole("button", { name: "signOut" }));
    await waitFor(() => expect(mockLogout).toHaveBeenCalledWith("/t/T1"));
    expect(toast.error).not.toHaveBeenCalled();
  });

  it("tells the guest when signing out failed", async () => {
    jest.spyOn(console, "error").mockImplementation(() => {});
    mockLogout.mockRejectedValue(new Error("offline"));
    render(<CustomerProfile signOutPath="/t/T1" />);
    fireEvent.click(await screen.findByRole("button", { name: "signOut" }));
    await waitFor(() => expect(toast.error).toHaveBeenCalled());
    expect(screen.getByRole("button", { name: "signOut" })).toBeEnabled();
  });

  it("shows an error toast and keeps edit mode open when profile save fails", async () => {
    (crmAPI.updateProfile as jest.Mock).mockRejectedValue(new Error("400"));

    render(<CustomerProfile />);
    await waitFor(() => expect(screen.getByText("profileInfo")).toBeInTheDocument());

    // Enter edit mode: settings (1st) then edit (2nd) are the only icon-only
    // buttons in the header before "saveChanges" appears.
    enterEditMode();

    // Save.
    fireEvent.click(screen.getByText("saveChanges"));

    await waitFor(() => {
      expect(toast.error).toHaveBeenCalledWith("updateError");
    });
    // Edit form is still mounted (name input present) -> not closed silently.
    expect(screen.getByLabelText("name")).toBeInTheDocument();
    expect(mockRefreshCustomer).not.toHaveBeenCalled();
  });

  it("shows a success toast and refreshes on a successful profile save", async () => {
    (crmAPI.updateProfile as jest.Mock).mockResolvedValue({});

    render(<CustomerProfile />);
    await waitFor(() => expect(screen.getByText("profileInfo")).toBeInTheDocument());
    enterEditMode();
    fireEvent.click(screen.getByText("saveChanges"));

    await waitFor(() => {
      expect(toast.success).toHaveBeenCalledWith("updateSuccess");
    });
    expect(mockRefreshCustomer).toHaveBeenCalled();
  });
});

describe("CustomerProfile multi-currency spend total localization", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    mockProfileLocale = "en";
  });

  // When a customer has spent across businesses using DIFFERENT currencies, the
  // total can't be labeled with one currency, so it renders as a bare number.
  // That number must still group in the diner's selected locale, not a hardcoded
  // en-US. 1500 + 1234 = 2734 -> German "2.734", en-US "2,734".
  function twoCurrencyBusinesses() {
    return [
      { id: 1, total_spent: 1500, visit_count: 2, loyalty_points: 0, business: { name: "A", default_currency: "USD" } },
      { id: 2, total_spent: 1234, visit_count: 1, loyalty_points: 0, business: { name: "B", default_currency: "EUR" } },
    ];
  }

  it("groups the currency-less total in the diner's selected locale (de)", async () => {
    mockProfileLocale = "de";
    (crmAPI.getBusinesses as jest.Mock).mockResolvedValue(twoCurrencyBusinesses());

    render(<CustomerProfile />);

    expect(await screen.findByText("2.734")).toBeInTheDocument();
    expect(screen.queryByText("2,734")).not.toBeInTheDocument();
  });

  it("groups the currency-less total in en-US when no locale is selected", async () => {
    (crmAPI.getBusinesses as jest.Mock).mockResolvedValue(twoCurrencyBusinesses());

    render(<CustomerProfile />);

    expect(await screen.findByText("2,734")).toBeInTheDocument();
  });
});

describe("CustomerProfile birthday is a calendar date", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    mockProfileLocale = "en";
    mockCustomer.birthday = "1990-05-12T00:00:00Z";
    (crmAPI.getBusinesses as jest.Mock).mockResolvedValue([]);
  });
  afterEach(() => {
    mockCustomer.birthday = "";
  });

  // The runner's own timezone applies: run with TZ=America/Buenos_Aires to see
  // the stored day differ from the local one.
  it("shows and re-saves the stored day in any timezone", async () => {
    (crmAPI.updateProfile as jest.Mock).mockResolvedValue({});

    render(<CustomerProfile />);
    expect(await screen.findByText("5/12/1990")).toBeInTheDocument();

    fireEvent.click(screen.getAllByRole("button")[1]);
    expect(screen.getByLabelText("birthday")).toHaveValue("1990-05-12");
    fireEvent.change(screen.getByLabelText("phone"), {
      target: { value: "555" },
    });
    fireEvent.click(screen.getByText("saveChanges"));
    await waitFor(() =>
      expect(crmAPI.updateProfile).toHaveBeenCalledWith({
        name: "Ada",
        phone: "555",
        birthday: "1990-05-12",
      }),
    );
  });

  it("formats dates and points in the diner's selected locale", async () => {
    mockProfileLocale = "de";
    (crmAPI.getBusinesses as jest.Mock).mockResolvedValue([
      {
        id: 1,
        total_spent: 0,
        visit_count: 1,
        loyalty_points: 12345,
        last_visit_at: "2026-05-12T12:00:00Z",
        business: { name: "A", default_currency: "EUR" },
      },
    ]);

    render(<CustomerProfile />);

    expect(await screen.findByText("12.5.1990")).toBeInTheDocument();
    expect(screen.getByText("12.345")).toBeInTheDocument();
    expect(screen.getByText(/12\.5\.2026/)).toBeInTheDocument();
  });
});

describe("CustomerProfile preferences", () => {
  const savedPreferences = mockCustomer.preferences;
  beforeEach(() => {
    jest.clearAllMocks();
    (crmAPI.getBusinesses as jest.Mock).mockResolvedValue([]);
  });
  afterEach(() => {
    mockCustomer.preferences = savedPreferences;
  });

  const openPreferences = () =>
    fireEvent.click(screen.getAllByRole("button")[0]);

  it("starts every switch off when the guest never chose", async () => {
    render(<CustomerProfile />);
    await screen.findByText("profileInfo");
    openPreferences();
    for (const box of screen.getAllByRole("checkbox")) {
      expect(box).not.toBeChecked();
    }
  });

  it("forgets switches changed before Cancel", async () => {
    mockCustomer.preferences = { share_data_with_businesses: true };
    render(<CustomerProfile />);
    await screen.findByText("profileInfo");
    openPreferences();
    fireEvent.click(screen.getByLabelText("shareDataWithBusinesses"));
    expect(screen.getByLabelText("shareDataWithBusinesses")).not.toBeChecked();
    fireEvent.click(screen.getByText("cancel"));
    expect(screen.queryByLabelText("shareDataWithBusinesses")).toBeNull();

    openPreferences();
    expect(screen.getByLabelText("shareDataWithBusinesses")).toBeChecked();
    expect(crmAPI.updatePreferences).not.toHaveBeenCalled();
  });

  it("sends only the switches the guest changed", async () => {
    (crmAPI.updatePreferences as jest.Mock).mockResolvedValue({});
    render(<CustomerProfile />);
    await screen.findByText("profileInfo");
    openPreferences();
    fireEvent.click(screen.getByLabelText("shareDataWithBusinesses"));
    fireEvent.click(screen.getByText("saveChanges"));
    await waitFor(() =>
      expect(crmAPI.updatePreferences).toHaveBeenCalledWith({
        share_data_with_businesses: true,
      }),
    );
  });

  // refreshCustomer swallows its error and leaves the old customer in place.
  it("shows the saved switches when the refresh after saving failed", async () => {
    mockCustomer.preferences = {
      receive_promotions: true,
      receive_newsletters: true,
    };
    (crmAPI.updatePreferences as jest.Mock).mockResolvedValue({});
    render(<CustomerProfile />);
    await screen.findByText("profileInfo");
    openPreferences();
    fireEvent.click(screen.getByLabelText("receivePromotions"));
    fireEvent.click(screen.getByText("saveChanges"));
    await waitFor(() => expect(mockRefreshCustomer).toHaveBeenCalled());
    await screen.findByText("profileInfo");

    openPreferences();
    expect(screen.getByLabelText("receivePromotions")).not.toBeChecked();
    expect(screen.getByLabelText("receiveNewsletters")).toBeChecked();
    fireEvent.click(screen.getByLabelText("shareDataWithBusinesses"));
    fireEvent.click(screen.getByText("saveChanges"));
    await waitFor(() =>
      expect(crmAPI.updatePreferences).toHaveBeenLastCalledWith({
        share_data_with_businesses: true,
      }),
    );
  });

  it("never breaks a long amount inside the number", async () => {
    mockProfileLocale = "es";
    (crmAPI.getBusinesses as jest.Mock).mockResolvedValue([
      { id: 1, total_spent: 1284500.5, visit_count: 2, loyalty_points: 0, business: { name: "A", default_currency: "ARS" } },
    ]);
    render(<CustomerProfile />);
    const amounts = await screen.findAllByText(/284500/);
    expect(amounts).toHaveLength(2);
    for (const amount of amounts) {
      expect(amount).toHaveClass("whitespace-nowrap");
      expect(amount).not.toHaveClass("text-lg");
    }
  });
});
