/** @jest-environment jsdom */
/**
 * A new venue's first menu, on a server without AI: paste a list, review it,
 * import it; or build it by hand without reopening a form for every dish.
 */
import React from "react";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { MenuCategory } from "@/api/business";

let mockMenu: MenuCategory[] = [];
let mockLoad = { isLoading: false, loadFailed: false };
let mockLocale = "en";
let mockQuery = "";
let mockSetup: Record<string, unknown> | null = null;
const mockListeners = new Set<() => void>();
const mockSetMenu = (menu: MenuCategory[]) => {
  mockMenu = menu;
  mockListeners.forEach((listener) => listener());
};

jest.mock("next/navigation", () => ({
  ...jest.requireActual("next/navigation"),
  useSearchParams: () => new URLSearchParams(mockQuery),
  usePathname: () => "/business/1/dashboard",
  useRouter: () => ({ push: jest.fn(), replace: jest.fn() }),
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => {
  const { getTranslation } = jest.requireActual("@/i18n/getTranslation");
  return {
    getTranslation,
    useSimpleLocale: () => ({ locale: mockLocale, setLocale: jest.fn() }),
  };
});
jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({ isStaffUser: false }),
}));
jest.mock("@/contexts/CookieConsentContext", () => ({
  useSuppressCookieBanner: jest.fn(),
}));
jest.mock("@/hooks/useBusinessAccess", () => ({
  useBusinessAccess: () => ({ hasAccess: true, aiConfigured: false, loading: false }),
}));
jest.mock("../../onboarding/setupStatusCache", () => ({
  ...jest.requireActual("../../onboarding/setupStatusCache"),
  useSetupStatus: () => mockSetup,
}));
jest.mock("@/api/inventory", () => ({
  inventoryApi: { getSummary: jest.fn().mockResolvedValue({ menu_item_statuses: [] }) },
}));
jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { error: jest.fn(), success: jest.fn() },
}));

const mockImport = jest.fn();
const mockTables = jest.fn();
jest.mock("@/api/business", () => ({
  ...jest.requireActual("@/api/business"),
  importExtractedMenu: (...args: unknown[]) => mockImport(...args),
  getBusinessTables: (...args: unknown[]) => mockTables(...args),
}));

const mockLoadMenu = jest.fn();
jest.mock("../hooks/useMenuData", () => ({
  useMenuData: () => {
    const React = jest.requireActual("react") as typeof import("react");
    const { getTranslation } = jest.requireActual("@/i18n/getTranslation");
    const [, update] = React.useReducer((n: number) => n + 1, 0);
    React.useEffect(() => {
      mockListeners.add(update);
      return () => void mockListeners.delete(update);
    }, []);
    return {
      business: { id: 1, name: "La Esquina" },
      menu: mockMenu,
      setMenu: mockSetMenu,
      menuVersion: 1,
      setMenuVersion: jest.fn(),
      ...mockLoad,
      error: null,
      setError: jest.fn(),
      defaultCurrency: "ARS",
      loadMenu: mockLoadMenu,
      tString: (key: string, params?: Record<string, string | number>) =>
        getTranslation(`businessDashboard.dashboard.menuBuilder.${key}`, mockLocale, params),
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
    };
  },
}));
jest.mock("../hooks/useMenuMutations", () => ({
  useMenuMutations: () => {
    const React = jest.requireActual("react") as typeof import("react");
    const [selectedCategoryIndex, setSelectedCategoryIndex] = React.useState(0);
    return {
      selectedCategoryIndex,
      setSelectedCategoryIndex,
      selectedItemIndex: 0,
      setSelectedItemIndex: jest.fn(),
      editingCategory: null,
      setEditingCategory: jest.fn(),
      editingItem: null,
      setEditingItem: jest.fn(),
      handleAddCategory: async (name: string) => {
        mockSetMenu([...mockMenu, { name, description: "", items: [] }]);
        return true;
      },
      handleAddItem: async (item: MenuCategory["items"][number]) => {
        mockSetMenu(
          mockMenu.map((category, index) =>
            index === selectedCategoryIndex
              ? { ...category, items: [...category.items, item] }
              : category,
          ),
        );
        return true;
      },
      handleUpdateCategory: jest.fn(),
      handleDeleteCategory: jest.fn(),
      handleUpdateItem: jest.fn(),
      handleDeleteItem: jest.fn(),
      handleGenerateBreakdown: jest.fn(),
      handleGeneratePhoto: jest.fn(),
      handleEnhancePhoto: jest.fn(),
    };
  },
}));

import MenuBuilder from "../index";
import { parseInstanceInfo } from "@/lib/instance/instanceInfo";
import { resetInstanceCacheForTests, setInstanceForTests } from "@/hooks/useInstance";

const dish = { name: "Soup", description: "", price: 8, is_available: true } as
  MenuCategory["items"][number];

beforeEach(() => {
  jest.clearAllMocks();
  mockMenu = [];
  mockLoad = { isLoading: false, loadFailed: false };
  mockLocale = "en";
  mockQuery = "";
  mockSetup = null;
  mockTables.mockResolvedValue({ tables: [] });
  mockImport.mockResolvedValue({ requires_confirmation: false });
  setInstanceForTests(
    parseInstanceInfo({ registration_mode: "invite", features: { ai: false } })!,
  );
});
afterEach(async () => {
  resetInstanceCacheForTests();
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 50));
  });
});

const open = async () => {
  render(<MenuBuilder businessId={1} />);
  await act(async () => {});
  return userEvent.setup();
};

const LIST = `Entradas
Empanada de carne  $1.500
Provoleta  $6.800
Principales
Milanesa napolitana  $12.500
Bife de chorizo  $18.900
Ñoquis  $9.200
Bebidas
Agua  $1.800
Cerveza  $3.500
Vino de la casa  $7.000
Postres
Flan  $3.900
Panqueque  $4.200`;

it("pastes ten dishes, reviews and imports them with AI off", async () => {
  const user = await open();
  await user.click(screen.getByText("Paste or type a list"));
  const field = await screen.findByRole("textbox", { name: "Paste or type a list" });
  await user.click(field);
  await user.paste(LIST);
  expect(screen.getByText("10 dishes.")).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Review menu" }));
  await user.click(await screen.findByRole("button", { name: "Import to menu" }));

  await waitFor(() => expect(mockImport).toHaveBeenCalledTimes(1));
  const imported = (mockImport.mock.calls[0][1] as MenuCategory[]).map(
    ({ name, items }) => [name, items.map((item) => [item.name, item.price])],
  );
  expect(imported).toEqual([
    ["Entradas", [["Empanada de carne", 1500], ["Provoleta", 6800]]],
    [
      "Principales",
      [["Milanesa napolitana", 12500], ["Bife de chorizo", 18900], ["Ñoquis", 9200]],
    ],
    ["Bebidas", [["Agua", 1800], ["Cerveza", 3500], ["Vino de la casa", 7000]]],
    ["Postres", [["Flan", 3900], ["Panqueque", 4200]]],
  ]);
  expect(mockLoadMenu).toHaveBeenCalled();
});

it("keeps the pasted text after a look at the review, and asks before closing", async () => {
  const user = await open();
  await user.click(screen.getByText("Paste or type a list"));
  await user.click(await screen.findByRole("textbox", { name: "Paste or type a list" }));
  await user.paste("Soup  8");
  await user.click(screen.getByRole("button", { name: "Review menu" }));
  await user.click(await screen.findByRole("button", { name: "Back" }));
  expect(
    await screen.findByRole("textbox", { name: "Paste or type a list" }),
  ).toHaveValue("Soup  8");
  await user.keyboard("{Escape}");
  await user.click(screen.getByRole("button", { name: "Close" }));
  expect(await screen.findByText("Discard this menu?")).toBeInTheDocument();
});

it("opens the first dish after the first category, and stays open for the next", async () => {
  const user = await open();
  await user.click(screen.getByText("Build it by hand"));
  await user.click(await screen.findByRole("button", { name: "Mains" }));
  await user.click(screen.getByRole("button", { name: "Create category" }));

  const name = () => screen.findByRole("textbox", { name: /^Item name/ });
  const price = () => screen.getByRole("textbox", { name: /^Price/ });
  await user.type(await name(), "Soup");
  await user.type(price(), "8");
  await user.click(screen.getByRole("button", { name: "Save and add another" }));
  await waitFor(() => expect(mockMenu[0].items).toHaveLength(1));

  // No tap in between: the empty name has the cursor again.
  await waitFor(async () => expect(await name()).toHaveFocus());
  expect(await name()).toHaveValue("");
  await user.keyboard("Salad");
  await user.type(price(), "9.50");
  await user.click(screen.getByRole("button", { name: "Create item" }));
  await waitFor(() => expect(mockMenu[0].items).toHaveLength(2));
  expect(mockMenu[0].items.map((item) => [item.name, item.price])).toEqual([
    ["Soup", 8],
    ["Salad", 9.5],
  ]);
  await waitFor(() =>
    expect(screen.queryByRole("textbox", { name: /^Item name/ })).not.toBeInTheDocument(),
  );
});

it("offers the thousands reading of 12.500 in one tap", async () => {
  mockMenu = [{ name: "Mains", description: "", items: [] }];
  const user = await open();
  await user.click(screen.getAllByRole("button", { name: /Add item/i })[0]);
  await user.type(await screen.findByRole("textbox", { name: /^Item name/ }), "Bife");
  const price = screen.getByRole("textbox", { name: /^Price/ });
  await user.type(price, "12.500");
  await user.click(screen.getByRole("button", { name: /^Did you mean .*12,500/ }));
  await user.click(screen.getByRole("button", { name: "Create item" }));
  await waitFor(() => expect(mockMenu[0].items[0]?.price).toBe(12500));
});

describe("what an empty menu shows", () => {
  const tabs = () => screen.queryByText("Menu engineering");
  const search = () => screen.queryByPlaceholderText("Search menu items...");

  it("has no search, print or other tabs", async () => {
    await open();
    expect(tabs()).not.toBeInTheDocument();
    expect(search()).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /print/i })).not.toBeInTheDocument();
  });

  it("keeps them while the menu failed to load", async () => {
    mockLoad = { isLoading: false, loadFailed: true };
    await open();
    expect(tabs()).toBeInTheDocument();
  });

  it("keeps them when a search finds nothing", async () => {
    mockMenu = [{ name: "Mains", description: "", items: [dish] }];
    const user = await open();
    await user.type(search()!, "zzz");
    expect(search()).toBeInTheDocument();
    expect(tabs()).toBeInTheDocument();
  });
});

describe("the next step", () => {
  const step = () => screen.findByTestId("menu-next-step");

  it("greets the new venue by name", async () => {
    mockQuery = "tab=menu&onboarding=first-value";
    await open();
    expect(await step()).toHaveTextContent("La Esquina is ready. Next: your menu.");
  });

  it("goes to the tables after the first dish", async () => {
    mockQuery = "tab=menu&onboarding=first-value";
    mockMenu = [{ name: "Mains", description: "", items: [dish] }];
    await open();
    expect(await step()).toHaveTextContent("Your menu has 1 dish. Next: your tables.");
    expect(within(await step()).getByRole("link", { name: "Set up tables" })).toHaveAttribute(
      "href",
      "?tab=tables",
    );
  });

  it("opens the guest page once there is a dish and a table", async () => {
    mockQuery = "tab=menu&onboarding=first-value";
    mockMenu = [{ name: "Mains", description: "", items: [dish] }];
    mockTables.mockResolvedValue({ tables: [{ id: 1, table_code: "AB 12", is_active: true }] });
    await open();
    expect(within(await step()).getByRole("link", { name: "See as a guest" })).toHaveAttribute(
      "href",
      "/t/AB%2012",
    );
  });

  it("offers nothing while the tables are unknown, or once set up", async () => {
    mockQuery = "tab=menu&onboarding=first-value";
    mockMenu = [{ name: "Mains", description: "", items: [dish] }];
    mockTables.mockRejectedValue(new Error("down"));
    await open();
    expect(screen.queryByTestId("menu-next-step")).not.toBeInTheDocument();
  });

  it("stays away from a venue that is running", async () => {
    mockSetup = { required_done: true, has_first_order: true };
    mockMenu = [{ name: "Mains", description: "", items: [dish] }];
    await open();
    expect(mockTables).not.toHaveBeenCalled();
    expect(screen.queryByTestId("menu-next-step")).not.toBeInTheDocument();
  });
});

describe("one solid button", () => {
  const solid = () =>
    [...screen.queryAllByRole("button"), ...screen.queryAllByRole("link")]
      .filter((element) => /(^| )bg-brand( |$)/.test(element.className))
      .map((element) => element.textContent);

  it("leaves an empty menu to its cards", async () => {
    await open();
    expect(screen.getByText("Build it by hand")).toBeInTheDocument();
    expect(screen.queryByTestId("menu-paste-list")).not.toBeInTheDocument();
    expect(solid()).toEqual([]);
  });

  it("is the first dish while there are only categories", async () => {
    mockMenu = [
      { name: "Mains", description: "", items: [] },
      { name: "Drinks", description: "", items: [] },
    ];
    await open();
    expect(solid()).toEqual(["Add item"]);
  });

  it("is the way to the tables while the venue is set up", async () => {
    mockQuery = "tab=menu&onboarding=first-value";
    mockMenu = [{ name: "Mains", description: "", items: [dish] }];
    await open();
    await screen.findByTestId("menu-next-step");
    expect(solid()).toEqual(["Set up tables"]);
  });

  it("is the new category afterwards", async () => {
    mockMenu = [{ name: "Mains", description: "", items: [dish] }];
    await open();
    expect(solid()).toEqual(["Add category"]);
  });
});
