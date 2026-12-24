/** @jest-environment jsdom */
/**
 * Staff without the write permissions used to get the full editor, and the
 * backend refused every change. The controls now follow the permission map.
 */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

let mockIsStaff = true;
let mockPermissions: string[] = [];
const mockMenuListProps = jest.fn();
const mockToastError = jest.fn();
jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({ isStaffUser: mockIsStaff }),
}));
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => ({ permissions: mockPermissions }),
}));
const mockGetMenuEngineering = jest.fn();
const mockGetSummary = jest.fn().mockResolvedValue({ menu_item_statuses: [] });
jest.mock("@/api/menuEngineering", () => ({
  ...jest.requireActual("@/api/menuEngineering"),
  menuEngineeringApi: {
    getMenuEngineering: (...a: unknown[]) => mockGetMenuEngineering(...a),
  },
}));
jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { error: (...a: unknown[]) => mockToastError(...a) },
}));

const mockSetError = jest.fn();

// useMenuData returns a populated `error` (as if a mutation just failed).
jest.mock("../hooks/useMenuData", () => ({
  useMenuData: () => ({
    // The other tabs only show once there is a menu.
    menu: [{ name: "Mains", description: "", items: [] }],
    setMenu: jest.fn(),
    menuVersion: 1,
    setMenuVersion: jest.fn(),
    isLoading: false,
    error: null,
    setError: mockSetError,
    defaultCurrency: "USD",
    loadMenu: jest.fn(),
    tString: (k: string) => k,
    supportedLanguages: [],
    businessLanguages: [],
    selectedLanguages: [],
    setSelectedLanguages: jest.fn(),
    defaultLanguage: "en",
    setDefaultLanguage: jest.fn(),
    isLanguageLoading: false,
    currentViewLanguage: "en",
    setCurrentViewLanguage: jest.fn(),
    languagesLoaded: true,
    handleTranslateMenu: jest.fn(),
    handleSyncAllTranslations: jest.fn(),
    handleLanguageUpdate: jest.fn(),
    isTranslating: false,
    syncProgress: null,
  }),
}));

jest.mock("../hooks/useMenuMutations", () => ({
  useMenuMutations: () => ({
    selectedCategoryIndex: 0,
    setSelectedCategoryIndex: jest.fn(),
    selectedItemIndex: 0,
    setSelectedItemIndex: jest.fn(),
    editingCategory: null,
    setEditingCategory: jest.fn(),
    editingItem: null,
    setEditingItem: jest.fn(),
    handleAddCategory: jest.fn(),
    handleUpdateCategory: jest.fn(),
    handleDeleteCategory: jest.fn(),
    handleAddItem: jest.fn(),
    handleUpdateItem: jest.fn(),
    handleDeleteItem: jest.fn(),
    handleGenerateBreakdown: jest.fn(),
    handleGeneratePhoto: jest.fn(),
    handleEnhancePhoto: jest.fn(),
    isGeneratingBreakdown: false,
    isGeneratingPhoto: false,
    isEnhancingPhoto: false,
  }),
}));

jest.mock("@/hooks/useBusinessAccess", () => ({
  useBusinessAccess: () => ({ hasAccess: true, aiConfigured: false, loading: false }),
}));

jest.mock("@/api/inventory", () => ({
  inventoryApi: { getSummary: () => mockGetSummary() },
}));

// Stub the heavy child components — irrelevant to the error-surfacing behavior.
jest.mock("../components/MenuPageHeader", () => ({ MenuPageHeader: () => null }));
jest.mock("../components/ActiveLanguagePills", () => ({ ActiveLanguagePills: () => null }));
jest.mock("../components/AIMenuOnboardingModal", () => ({ AIMenuOnboardingModal: () => null }));
jest.mock("../components/MenuList", () => ({ MenuList: (props: unknown) => {
    mockMenuListProps(props);
    return null;
  } }));
jest.mock("../MenuLoadingSkeleton", () => ({ MenuLoadingSkeleton: () => null }));
jest.mock("../../OffersManager", () => ({ __esModule: true, default: () => null }));
jest.mock("../../BundlesManager", () => ({ __esModule: true, default: () => null }));
jest.mock("../../modals/AddCategoryModal", () => ({ __esModule: true, default: () => null }));
jest.mock("../../modals/EditCategoryModal", () => ({ __esModule: true, default: () => null }));
jest.mock("../../modals/AddItemModal", () => ({ __esModule: true, default: () => null }));
jest.mock("../../modals/EditItemModal", () => ({ __esModule: true, default: () => null }));
jest.mock("../../modals/ConfirmationModal", () => ({ __esModule: true, default: () => null }));

import MenuBuilder from "../index";

beforeEach(() => {
  jest.clearAllMocks();
  mockIsStaff = true;
  mockPermissions = [];
  mockGetMenuEngineering.mockResolvedValue({ dishes: [] });
});

const flags = () => {
  const props = mockMenuListProps.mock.calls.at(-1)![0];
  return [props.canEditItems, props.canEditCategories, props.canWriteMenu];
};

it("gives a menu:read role a read-only menu", async () => {
  mockPermissions = ["menu:read"];
  render(<MenuBuilder businessId={1} />);
  await waitFor(() => expect(mockMenuListProps).toHaveBeenCalled());
  expect(flags()).toEqual([false, false, false]);
  expect(screen.queryByText("add.label")).not.toBeInTheDocument();
  expect(screen.queryByText("tabs.engineering")).not.toBeInTheDocument();
});

it("asks for stock levels only when the role may read them", async () => {
  mockPermissions = ["menu:read"];
  const { unmount } = render(<MenuBuilder businessId={1} />);
  await waitFor(() => expect(mockMenuListProps).toHaveBeenCalled());
  expect(mockGetSummary).not.toHaveBeenCalled();
  unmount();
  mockPermissions = ["menu:read", "inventory:read"];
  render(<MenuBuilder businessId={1} />);
  await waitFor(() => expect(mockGetSummary).toHaveBeenCalled());
});

it("unlocks exactly what the role may do", async () => {
  mockPermissions = ["menu:read", "menu:items"];
  render(<MenuBuilder businessId={1} />);
  await waitFor(() => expect(mockMenuListProps).toHaveBeenCalled());
  expect(flags()).toEqual([true, false, false]);
});

it("leaves the owner's editor complete", async () => {
  mockIsStaff = false;
  render(<MenuBuilder businessId={1} />);
  await waitFor(() => expect(mockMenuListProps).toHaveBeenCalled());
  expect(flags()).toEqual([true, true, true]);
  expect(screen.getByText("add.label")).toBeInTheDocument();
});

it.each([
  [403, "menuEngineering.states.noAccess", false],
  [500, "menuEngineering.states.loadFailed", true],
])(
  "shows a %s from the engineering report as an error, not as no data",
  async (status, message, retryable) => {
    mockIsStaff = false;
    mockGetMenuEngineering.mockRejectedValue({ response: { status } });
    render(<MenuBuilder businessId={1} />);
    fireEvent.click(await screen.findByText("tabs.engineering"));
    expect(
      await screen.findByTestId("menu-engineering-error"),
    ).toHaveTextContent(message);
    expect(screen.queryByText("retryLoad") !== null).toBe(retryable);
  },
);
