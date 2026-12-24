/** @jest-environment jsdom */
import React from "react";
import { renderHook, act } from "@testing-library/react";
import { asDollars } from "@/types/money";

const mockGenerateMenuImage = jest.fn();
const mockRegenerateMenuItemImage = jest.fn();
const mockEnhanceMenuItemImage = jest.fn();
const mockAddMenuCategory = jest.fn();
const mockUpdateMenuCategory = jest.fn();
const mockAddMenuItem = jest.fn();
const mockUpdateMenuItem = jest.fn();

const mockToastSuccess = jest.fn();

jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: {
    success: (...a: unknown[]) => mockToastSuccess(...a),
    error: jest.fn(),
  },
}));

jest.mock("../../../../../api/business", () => ({
  businessApi: {
    generateMenuImage: (...a: unknown[]) => mockGenerateMenuImage(...a),
    regenerateMenuItemImage: (...a: unknown[]) =>
      mockRegenerateMenuItemImage(...a),
    enhanceMenuItemImage: (...a: unknown[]) => mockEnhanceMenuItemImage(...a),
    addMenuCategory: (...a: unknown[]) => mockAddMenuCategory(...a),
    updateMenuCategory: (...a: unknown[]) => mockUpdateMenuCategory(...a),
    addMenuItem: (...a: unknown[]) => mockAddMenuItem(...a),
    updateMenuItem: (...a: unknown[]) => mockUpdateMenuItem(...a),
  },
}));

import { useMenuMutations } from "../useMenuMutations";

const dailyLimitError = {
  response: {
    status: 429,
    data: {
      code: "image_daily_limit_reached",
      daily_limit: 500,
      resets_in_seconds: 21600,
    },
  },
};

const plain500Error = {
  response: {
    status: 500,
    data: { error: "internal error" },
  },
};

// A 429 from the generic rate limiter, with no `code`. The fair-use banner must
// discriminate on `data.code`, never on the 429 status: matching on status would
// render the banner with a 0-image limit that resets in 0 seconds and swallow the
// generic error toast, because a zeroed DailyLimitInfo object is still truthy.
const bareRateLimit429 = {
  response: {
    status: 429,
    data: { message: "too many requests" },
  },
};

const mockSetError = jest.fn();

function renderMutations() {
  return renderHook(() =>
    useMenuMutations({
      businessId: 7,
      menu: [],
      menuVersion: 1,
      setMenuVersion: jest.fn(),
      setMenu: jest.fn(),
      loadMenu: jest.fn().mockResolvedValue(undefined),
      setError: mockSetError,
      defaultCurrency: "USD",
      tString: (key: string) => key,
    }),
  );
}

beforeEach(() => jest.resetAllMocks());

// ── handleGenerateBreakdown ──────────────────────────────────────────────────

it("handleGenerateBreakdown: 429 daily-limit populates state and does not setError", async () => {
  mockGenerateMenuImage.mockRejectedValueOnce(dailyLimitError);
  const { result } = renderMutations();

  await act(async () => {
    await result.current.handleGenerateBreakdown("Burger", "Beef");
  });

  expect(result.current.dailyLimitReached).toEqual({
    dailyLimit: 500,
    resetsInSeconds: 21600,
  });
  expect(mockSetError).not.toHaveBeenCalled();
});

it("handleGenerateBreakdown: plain 500 leaves state null and calls setError", async () => {
  mockGenerateMenuImage.mockRejectedValueOnce(plain500Error);
  const { result } = renderMutations();

  await act(async () => {
    await result.current.handleGenerateBreakdown("Burger", "Beef");
  });

  expect(result.current.dailyLimitReached).toBeNull();
  expect(mockSetError).toHaveBeenCalled();
});

it("handleGenerateBreakdown: forwards dietary tags and uses description as ingredients (#588)", async () => {
  mockGenerateMenuImage.mockResolvedValueOnce({ url: "https://x/breakdown.jpg" });
  const { result } = renderMutations();

  await act(async () => {
    await result.current.handleGenerateBreakdown(
      "Harvest Bowl",
      "Roasted vegetables, grains, herbs",
      ["vegetarian"],
    );
  });

  expect(mockGenerateMenuImage).toHaveBeenCalledWith(7, {
    name: "Harvest Bowl",
    description: "Roasted vegetables, grains, herbs",
    ingredients: "Roasted vegetables, grains, herbs",
    dietary_tags: ["vegetarian"],
  });
});

it("handleGenerateBreakdown: subsequent success clears dailyLimitReached", async () => {
  mockGenerateMenuImage
    .mockRejectedValueOnce(dailyLimitError)
    .mockResolvedValueOnce({ url: "https://x/generated.png" });
  const { result } = renderMutations();

  await act(async () => {
    await result.current.handleGenerateBreakdown("Burger", "Beef");
  });
  expect(result.current.dailyLimitReached).toEqual({
    dailyLimit: 500,
    resetsInSeconds: 21600,
  });

  await act(async () => {
    await result.current.handleGenerateBreakdown("Burger", "Beef");
  });
  expect(result.current.dailyLimitReached).toBeNull();
});

// ── handleGeneratePhoto ──────────────────────────────────────────────────────

it("handleGeneratePhoto: 429 daily-limit populates state and does not setError", async () => {
  mockRegenerateMenuItemImage.mockRejectedValueOnce(dailyLimitError);
  const { result } = renderMutations();

  await act(async () => {
    await result.current.handleGeneratePhoto("Burger", "Beef");
  });

  expect(result.current.dailyLimitReached).toEqual({
    dailyLimit: 500,
    resetsInSeconds: 21600,
  });
  expect(mockSetError).not.toHaveBeenCalled();
});

it("handleGeneratePhoto: plain 500 leaves state null and calls setError", async () => {
  mockRegenerateMenuItemImage.mockRejectedValueOnce(plain500Error);
  const { result } = renderMutations();

  await act(async () => {
    await result.current.handleGeneratePhoto("Burger", "Beef");
  });

  expect(result.current.dailyLimitReached).toBeNull();
  expect(mockSetError).toHaveBeenCalled();
});

it("handleGeneratePhoto: subsequent success clears dailyLimitReached", async () => {
  mockRegenerateMenuItemImage
    .mockRejectedValueOnce(dailyLimitError)
    .mockResolvedValueOnce({ url: "https://x/photo.png", credit: "c1" });
  const { result } = renderMutations();

  await act(async () => {
    await result.current.handleGeneratePhoto("Burger", "Beef");
  });
  expect(result.current.dailyLimitReached).toEqual({
    dailyLimit: 500,
    resetsInSeconds: 21600,
  });

  await act(async () => {
    await result.current.handleGeneratePhoto("Burger", "Beef");
  });
  expect(result.current.dailyLimitReached).toBeNull();
});

// ── handleEnhancePhoto ───────────────────────────────────────────────────────

it("handleEnhancePhoto: 429 daily-limit populates state and does not setError", async () => {
  mockEnhanceMenuItemImage.mockRejectedValueOnce(dailyLimitError);
  const { result } = renderMutations();

  await act(async () => {
    await result.current.handleEnhancePhoto(
      "Burger",
      "Beef",
      "https://x/a.png",
    );
  });

  expect(result.current.dailyLimitReached).toEqual({
    dailyLimit: 500,
    resetsInSeconds: 21600,
  });
  expect(mockSetError).not.toHaveBeenCalled();
});

it("handleEnhancePhoto: plain 500 leaves state null and calls setError", async () => {
  mockEnhanceMenuItemImage.mockRejectedValueOnce(plain500Error);
  const { result } = renderMutations();

  await act(async () => {
    await result.current.handleEnhancePhoto(
      "Burger",
      "Beef",
      "https://x/a.png",
    );
  });

  expect(result.current.dailyLimitReached).toBeNull();
  expect(mockSetError).toHaveBeenCalled();
});

it("handleEnhancePhoto: subsequent success clears dailyLimitReached", async () => {
  mockEnhanceMenuItemImage
    .mockRejectedValueOnce(dailyLimitError)
    .mockResolvedValueOnce({ url: "https://x/photo.png", credit: "c1" });
  const { result } = renderMutations();

  await act(async () => {
    await result.current.handleEnhancePhoto(
      "Burger",
      "Beef",
      "https://x/a.png",
    );
  });
  expect(result.current.dailyLimitReached).toEqual({
    dailyLimit: 500,
    resetsInSeconds: 21600,
  });

  await act(async () => {
    await result.current.handleEnhancePhoto(
      "Burger",
      "Beef",
      "https://x/a.png",
    );
  });
  expect(result.current.dailyLimitReached).toBeNull();
});

// ── the code-vs-status discriminator ─────────────────────────────────────────
// readDailyLimit must key off `data.code`, not the 429 status. Matching on
// status shipped undefended once already in this campaign. Every path that can
// raise the fair-use banner needs its own bare-429 test: without one, swapping
// the predicate to `status === 429` leaves the whole suite green.

it("handleGenerateBreakdown: a bare rate-limiter 429 is not the fair-use limit", async () => {
  mockGenerateMenuImage.mockRejectedValueOnce(bareRateLimit429);
  const { result } = renderMutations();

  await act(async () => {
    await result.current.handleGenerateBreakdown("Burger", "Beef");
  });

  expect(result.current.dailyLimitReached).toBeNull();
  expect(mockSetError).toHaveBeenCalled();
});

it("handleGeneratePhoto: a bare rate-limiter 429 is not the fair-use limit", async () => {
  mockRegenerateMenuItemImage.mockRejectedValueOnce(bareRateLimit429);
  const { result } = renderMutations();

  await act(async () => {
    await result.current.handleGeneratePhoto("Burger", "Beef");
  });

  expect(result.current.dailyLimitReached).toBeNull();
  expect(mockSetError).toHaveBeenCalled();
});

it("handleEnhancePhoto: a bare rate-limiter 429 is not the fair-use limit", async () => {
  mockEnhanceMenuItemImage.mockRejectedValueOnce(bareRateLimit429);
  const { result } = renderMutations();

  await act(async () => {
    await result.current.handleEnhancePhoto(
      "Burger",
      "Beef",
      "https://x/a.png",
    );
  });

  expect(result.current.dailyLimitReached).toBeNull();
  expect(mockSetError).toHaveBeenCalled();
});

it("manual menu writes expose dropped fields and retry only after confirmation", async () => {
  const report = {
    dropped_allergens: 1,
    dropped_dietary_tags: 0,
    dropped_items: 0,
    retained: [],
    dropped: [{
      category_index: 0,
      category_name: "Mains",
      item_index: 0,
      item_name: "Taco",
      field: "allergens",
      value: "unknown",
      reason: "unknown_enum_value",
    }],
  };
  mockAddMenuItem
    .mockResolvedValueOnce({
      message: "review",
      requires_confirmation: true,
      sanitization: report,
    })
    .mockResolvedValueOnce({
      message: "saved",
      version: 2,
      requires_confirmation: false,
      sanitization: report,
      item: { id: "item-2", name: "Taco", price: 12, is_available: true },
    });
  const setMenuVersion = jest.fn();
  const setMenu = jest.fn();
  const { result } = renderHook(() =>
    useMenuMutations({
      businessId: 7,
      menu: [{ id: "cat-1", name: "Mains", description: "", items: [] }],
      menuVersion: 1,
      setMenuVersion,
      setMenu,
      loadMenu: jest.fn().mockResolvedValue(undefined),
      setError: mockSetError,
      defaultCurrency: "USD",
      tString: (key: string) => key,
    }),
  );

  act(() => result.current.setSelectedCategoryIndex(0));
  await act(async () => {
    await result.current.handleAddItem({
      name: "Taco",
      description: "",
      price: asDollars(12),
      is_available: true,
      allergens: ["unknown"],
    });
  });

  expect(result.current.sanitizationReview).toEqual({ kind: "add-item", report });
  expect(mockAddMenuItem).toHaveBeenCalledTimes(1);
  expect(setMenuVersion).not.toHaveBeenCalled();
  expect(setMenu).not.toHaveBeenCalled();

  let confirmedKind: string | null = null;
  await act(async () => {
    confirmedKind = await result.current.confirmPendingSanitization();
  });

  expect(confirmedKind).toBe("add-item");
  expect(mockAddMenuItem).toHaveBeenLastCalledWith(
    7,
    0,
    expect.objectContaining({ name: "Taco" }),
    1,
    "cat-1",
    true,
  );
  expect(result.current.sanitizationReview).toBeNull();
  expect(setMenuVersion).toHaveBeenCalledWith(2);
  expect(setMenu).toHaveBeenCalledTimes(1);
});

function applyMenuUpdater(
  setMenu: jest.Mock,
  current: Array<{ id?: string; name: string; items: Array<Record<string, unknown>> }>,
) {
  const updater = setMenu.mock.calls.at(-1)?.[0];
  if (typeof updater !== "function") {
    throw new Error("expected setMenu to receive a functional updater");
  }
  return updater(current);
}

it("handleToggleEightySix flips availability without opening edit", async () => {
  const steak = {
    id: "steak",
    name: "Steak Plate",
    description: "",
    price: asDollars(42),
    is_available: true,
    currency: "USD",
  };
  const menu = [
    { id: "cat-1", name: "Mains", description: "", items: [steak] },
  ];
  const setMenu = jest.fn();
  const setMenuVersion = jest.fn();
  const loadMenu = jest.fn().mockResolvedValue(undefined);
  mockUpdateMenuItem.mockResolvedValueOnce({
    version: 4,
    requires_confirmation: false,
    item: { ...steak, is_available: false },
  });

  const { result } = renderHook(() =>
    useMenuMutations({
      businessId: 7,
      menu,
      menuVersion: 3,
      setMenuVersion,
      setMenu,
      loadMenu,
      setError: mockSetError,
      defaultCurrency: "USD",
      tString: (key: string) => key,
    }),
  );

  let ok = false;
  await act(async () => {
    ok = Boolean(await result.current.handleToggleEightySix(0, 0));
  });

  expect(ok).toBe(true);
  expect(mockUpdateMenuItem).toHaveBeenCalledWith(
    7,
    0,
    0,
    expect.objectContaining({ id: "steak", is_available: false }),
    3,
    "cat-1",
    "steak",
  );
  expect(setMenuVersion).toHaveBeenCalledWith(4);
  const patched = applyMenuUpdater(setMenu, menu);
  expect(patched[0].items[0].is_available).toBe(false);
  expect(loadMenu).toHaveBeenCalled();
  expect(mockToastSuccess).toHaveBeenCalledWith(
    expect.stringContaining("eightySix.markSuccess"),
  );
  expect(result.current.editingItem).toBeNull();
});

it("handleToggleEightySix restores a manually 86'd dish", async () => {
  const steak = {
    id: "steak",
    name: "Steak Plate",
    description: "",
    price: asDollars(42),
    is_available: false,
    currency: "USD",
  };
  const menu = [
    { id: "cat-1", name: "Mains", description: "", items: [steak] },
  ];
  const setMenu = jest.fn();
  mockUpdateMenuItem.mockResolvedValueOnce({
    version: 5,
    requires_confirmation: false,
    item: { ...steak, is_available: true },
  });

  const { result } = renderHook(() =>
    useMenuMutations({
      businessId: 7,
      menu,
      menuVersion: 4,
      setMenuVersion: jest.fn(),
      setMenu,
      loadMenu: jest.fn().mockResolvedValue(undefined),
      setError: mockSetError,
      defaultCurrency: "USD",
      tString: (key: string) => key,
    }),
  );

  await act(async () => {
    await result.current.handleToggleEightySix(0, 0);
  });

  expect(mockUpdateMenuItem).toHaveBeenCalledWith(
    7,
    0,
    0,
    expect.objectContaining({ id: "steak", is_available: true }),
    4,
    "cat-1",
    "steak",
  );
  const patched = applyMenuUpdater(setMenu, menu);
  expect(patched[0].items[0].is_available).toBe(true);
  expect(mockToastSuccess).toHaveBeenCalledWith(
    expect.stringContaining("eightySix.restoreSuccess"),
  );
});

it("handleToggleEightySix pins the 86 on an inventory-blocked dish [#727]", async () => {
  // Live venue 142 payload: inventory pulled demo-bife, so the operator menu
  // now reports is_available:false (same as guest) while the operator's own
  // switch — manual_available — is still on. Toggling has to read the stored
  // switch: reading the effective flag would send is_available:true and
  // "restore" a dish nobody had 86'd, changing nothing the guest can see.
  const bife = {
    id: "demo-bife",
    name: "Bife de chorizo",
    description: "",
    price: asDollars(240),
    is_available: false,
    manual_available: true,
    orderability_state: "inventory_out" as const,
    inventory_status: "out_of_stock",
    currency: "ARS",
  };
  const menu = [
    { id: "principales", name: "Principales", description: "", items: [bife] },
  ];
  const setMenu = jest.fn();
  mockUpdateMenuItem.mockResolvedValueOnce({
    version: 9,
    requires_confirmation: false,
    item: { ...bife, manual_available: false },
  });

  const { result } = renderHook(() =>
    useMenuMutations({
      businessId: 142,
      menu,
      menuVersion: 8,
      setMenuVersion: jest.fn(),
      setMenu,
      loadMenu: jest.fn().mockResolvedValue(undefined),
      setError: mockSetError,
      defaultCurrency: "ARS",
      tString: (key: string) => key,
    }),
  );

  await act(async () => {
    await result.current.handleToggleEightySix(0, 0);
  });

  expect(mockUpdateMenuItem).toHaveBeenCalledWith(
    142,
    0,
    0,
    expect.objectContaining({
      id: "demo-bife",
      is_available: false,
      manual_available: false,
    }),
    8,
    "principales",
    "demo-bife",
  );
  const patched = applyMenuUpdater(setMenu, menu);
  expect(patched[0].items[0].manual_available).toBe(false);
  expect(patched[0].items[0].is_available).toBe(false);
  expect(mockToastSuccess).toHaveBeenCalledWith(
    expect.stringContaining("eightySix.markSuccess"),
  );
});

it("handleToggleEightySix restores a hand-pulled dish that is also out of stock [#727]", async () => {
  // Both flags off: the operator 86'd it AND inventory is empty. Untoggling
  // must clear only the manual switch — the response still reports the dish
  // unsellable, and the card keeps its inventory badge.
  const bife = {
    id: "demo-bife",
    name: "Bife de chorizo",
    description: "",
    price: asDollars(240),
    is_available: false,
    manual_available: false,
    orderability_state: "inventory_out" as const,
    currency: "ARS",
  };
  const menu = [
    { id: "principales", name: "Principales", description: "", items: [bife] },
  ];
  const setMenu = jest.fn();
  mockUpdateMenuItem.mockResolvedValueOnce({
    version: 10,
    requires_confirmation: false,
    // Backend keeps is_available false: inventory still blocks the dish.
    item: { ...bife, manual_available: true },
  });

  const { result } = renderHook(() =>
    useMenuMutations({
      businessId: 142,
      menu,
      menuVersion: 9,
      setMenuVersion: jest.fn(),
      setMenu,
      loadMenu: jest.fn().mockResolvedValue(undefined),
      setError: mockSetError,
      defaultCurrency: "ARS",
      tString: (key: string) => key,
    }),
  );

  await act(async () => {
    await result.current.handleToggleEightySix(0, 0);
  });

  expect(mockUpdateMenuItem).toHaveBeenCalledWith(
    142,
    0,
    0,
    expect.objectContaining({ manual_available: true, is_available: true }),
    9,
    "principales",
    "demo-bife",
  );
  expect(mockToastSuccess).toHaveBeenCalledWith(
    expect.stringContaining("eightySix.restoreSuccess"),
  );
});

// ── categories ───────────────────────────────────────────────────────────────

function renderWithMenu(menu: Parameters<typeof useMenuMutations>[0]["menu"]) {
  return renderHook(() =>
    useMenuMutations({
      businessId: 7,
      menu,
      menuVersion: 1,
      setMenuVersion: jest.fn(),
      setMenu: jest.fn(),
      loadMenu: jest.fn().mockResolvedValue(undefined),
      setError: mockSetError,
      defaultCurrency: "USD",
      tString: (key: string) => key,
    }),
  );
}

it("renaming a category does not send its dishes back", async () => {
  mockUpdateMenuCategory.mockResolvedValue({ version: 2 });
  const category = {
    id: "c1",
    name: "Mains",
    description: "",
    items: [
      {
        id: "i1",
        name: "Wagyu",
        description: "",
        price: asDollars(25000),
        is_available: true,
      },
    ],
  };
  const { result } = renderWithMenu([category]);
  act(() => {
    result.current.setSelectedCategoryIndex(0);
    result.current.setEditingCategory(category);
  });
  await act(async () => {
    await result.current.handleUpdateCategory("Grill", "Hot");
  });

  const sent = mockUpdateMenuCategory.mock.calls[0][2];
  expect(sent).toMatchObject({ id: "c1", name: "Grill", description: "Hot" });
  expect(sent).not.toHaveProperty("items");
});

it("a second Create category press while the first is saving sends nothing", async () => {
  let finish!: (v: unknown) => void;
  mockAddMenuCategory.mockReturnValue(new Promise((r) => (finish = r)));
  const { result } = renderMutations();

  let first!: Promise<unknown>;
  let second!: Promise<unknown>;
  act(() => {
    first = result.current.handleAddCategory("Desserts", "");
    second = result.current.handleAddCategory("Desserts", "");
  });
  expect(result.current.isSavingCategory).toBe(true);
  await act(async () => {
    finish({ version: 2 });
    await Promise.all([first, second]);
  });

  expect(mockAddMenuCategory).toHaveBeenCalledTimes(1);
  expect(mockSetError).not.toHaveBeenCalledWith("categories.addError");
  expect(result.current.isSavingCategory).toBe(false);
});

// ── saving again after someone else changed the menu ─────────────────────────

describe("saving again after a version conflict", () => {
  type Menu = Parameters<typeof useMenuMutations>[0]["menu"];
  const dish = (id: string, name: string, price: number, rest = {}) => ({
    id,
    name,
    description: "",
    price: asDollars(price),
    is_available: true,
    manual_available: true,
    ...rest,
  });
  const conflict = { response: { status: 409 } };

  /** Keeps menu, version and error in state, as MenuBuilder does. */
  function renderLive(initial: Menu, afterReload: Menu | null) {
    const onItemEditRebased = jest.fn();
    const onCategoryEditRebased = jest.fn();
    const onEditTargetGone = jest.fn();
    const hook = renderHook(() => {
      const [menu, setMenu] = React.useState(initial);
      const [menuVersion, setMenuVersion] = React.useState(1);
      const [error, setError] = React.useState<string | null>(null);
      const mutations = useMenuMutations({
        businessId: 7,
        menu,
        menuVersion,
        setMenuVersion,
        setMenu,
        loadMenu: async () => {
          setError(null); // as useMenuData does
          await Promise.resolve();
          if (!afterReload) return undefined;
          setMenu(afterReload);
          setMenuVersion(2);
          return afterReload;
        },
        setError,
        defaultCurrency: "USD",
        tString: (key: string) => key,
        onItemEditRebased,
        onCategoryEditRebased,
        onEditTargetGone,
      });
      return { ...mutations, menu, error };
    });
    return { ...hook, onItemEditRebased, onCategoryEditRebased, onEditTargetGone };
  }

  const pizza = dish("pizza", "Pizza", 12);
  const burger = dish("burger", "Burger", 10, { images: ["burger.jpg"] });
  const salad = dish("salad", "Salad", 8);
  const mains = (...items: Menu[0]["items"]): Menu => [
    { id: "mains", name: "Mains", description: "", items },
  ];
  const openBurger = (result: { current: ReturnType<typeof useMenuMutations> & { menu: Menu } }) =>
    act(() => {
      result.current.setSelectedCategoryIndex(0);
      result.current.setSelectedItemIndex(1);
      result.current.setEditingItem(result.current.menu[0].items[1]);
    });

  it("saves the dish that was opened, not the one now in its row", async () => {
    mockUpdateMenuItem
      .mockRejectedValueOnce(conflict)
      .mockImplementationOnce(async (...a: unknown[]) => ({ version: 3, item: a[3] }));
    // The salad above was deleted, so the burger's old row now holds the pizza.
    const { result } = renderLive(mains(salad, burger, pizza), mains(burger, pizza));
    openBurger(result);
    const edited = { ...burger, price: asDollars(11) };

    await act(async () => {
      expect(await result.current.handleUpdateItem(edited)).toBe(false);
    });
    expect(result.current.error).toBe("versionConflict");
    await act(async () => {
      expect(await result.current.handleUpdateItem(edited)).toBe(true);
    });

    expect(mockUpdateMenuItem).toHaveBeenLastCalledWith(
      7, 0, 0, expect.objectContaining({ id: "burger", price: 11 }), 2, "mains", "burger", false,
    );
    expect(result.current.menu[0].items.map((i) => [i.name, i.price])).toEqual([
      ["Burger", 11],
      ["Pizza", 12],
    ]);
  });

  it("follows a dish that moved to another category", async () => {
    mockUpdateMenuItem.mockRejectedValueOnce(conflict).mockResolvedValueOnce({ version: 3 });
    const { result } = renderLive(mains(salad, burger), [
      ...mains(salad, pizza),
      { id: "grill", name: "Grill", description: "", items: [burger] },
    ]);
    openBurger(result);
    for (let i = 0; i < 2; i++) {
      await act(async () => {
        await result.current.handleUpdateItem({ ...burger, price: asDollars(11) });
      });
    }
    expect(mockUpdateMenuItem.mock.calls[1].slice(1, 3)).toEqual([1, 0]);
    expect(mockUpdateMenuItem.mock.calls[1].slice(5, 7)).toEqual(["grill", "burger"]);
  });

  it("keeps a sold-out mark and a price the operator did not touch", async () => {
    mockUpdateMenuItem.mockRejectedValueOnce(conflict).mockResolvedValueOnce({ version: 3 });
    const stored = { ...burger, price: asDollars(14), is_available: false, manual_available: false };
    const { result, onItemEditRebased } = renderLive(mains(salad, burger), mains(salad, stored));
    openBurger(result);
    const edited = { ...burger, description: "With cheese" };
    await act(async () => {
      await result.current.handleUpdateItem(edited);
    });
    // The open form now shows the stored price under the operator's text.
    const shown = onItemEditRebased.mock.calls[0][0];
    expect(shown).toMatchObject({ description: "With cheese", price: 14, manual_available: false });
    await act(async () => {
      await result.current.handleUpdateItem(shown);
    });
    expect(mockUpdateMenuItem.mock.calls[1][3]).toMatchObject({
      description: "With cheese",
      price: 14,
      is_available: false,
      images: ["burger.jpg"],
    });
  });

  it("an availability switch the operator did flip still wins", async () => {
    mockUpdateMenuItem.mockRejectedValueOnce(conflict).mockResolvedValueOnce({ version: 3 });
    const { result, onItemEditRebased } = renderLive(
      mains(salad, burger),
      mains(salad, { ...burger, price: asDollars(14) }),
    );
    openBurger(result);
    await act(async () => {
      await result.current.handleUpdateItem({ ...burger, is_available: false });
    });
    await act(async () => {
      await result.current.handleUpdateItem(onItemEditRebased.mock.calls[0][0]);
    });
    expect(mockUpdateMenuItem.mock.calls[1][3]).toMatchObject({ price: 14, is_available: false });
  });

  it("closes the window when the dish was deleted (404)", async () => {
    mockUpdateMenuItem.mockRejectedValueOnce({ response: { status: 404 } });
    const { result, onEditTargetGone } = renderLive(mains(salad, burger), mains(salad, pizza));
    openBurger(result);
    await act(async () => {
      await result.current.handleUpdateItem(burger);
    });
    expect(onEditTargetGone).toHaveBeenCalledWith("update-item");
    expect(result.current.error).toBe("items.gone");
  });

  it("leaves another dish's form alone when it was opened during the reload", async () => {
    let fail!: (e: unknown) => void;
    mockUpdateMenuItem.mockReturnValueOnce(new Promise((_, reject) => (fail = reject)));
    const { result, onItemEditRebased, onEditTargetGone } = renderLive(
      mains(salad, burger),
      mains(salad),
    );
    openBurger(result);
    let save!: Promise<unknown>;
    act(() => {
      save = result.current.handleUpdateItem(burger);
    });
    act(() => {
      result.current.setSelectedItemIndex(0);
      result.current.setEditingItem(result.current.menu[0].items[0]);
    });
    await act(async () => {
      fail(conflict);
      await save;
    });
    expect(onItemEditRebased).not.toHaveBeenCalled();
    expect(onEditTargetGone).not.toHaveBeenCalled();
    expect(result.current.editingItem?.id).toBe("salad");
  });

  it("matches a dish without an id by position and name only", async () => {
    mockUpdateMenuItem.mockRejectedValueOnce(conflict);
    const { id: _id, ...old } = burger;
    const { result, onEditTargetGone } = renderLive(mains(salad, old), mains(burger, pizza));
    openBurger(result);
    await act(async () => {
      await result.current.handleUpdateItem(old);
    });
    expect(onEditTargetGone).toHaveBeenCalledWith("update-item");
  });

  it("renames the category that was opened", async () => {
    mockUpdateMenuCategory.mockRejectedValueOnce(conflict).mockResolvedValueOnce({ version: 3 });
    const drinks = { id: "drinks", name: "Drinks", description: "", items: [] };
    const { result } = renderLive([...mains(), drinks], [
      { ...drinks, description: "Cold" },
      ...mains(),
    ]);
    act(() => {
      result.current.setSelectedCategoryIndex(1);
      result.current.setEditingCategory(result.current.menu[1]);
    });
    await act(async () => {
      await result.current.handleUpdateCategory("Bar", "");
    });
    await act(async () => {
      await result.current.handleUpdateCategory("Bar", "Cold");
    });
    expect(mockUpdateMenuCategory).toHaveBeenLastCalledWith(
      7, 0, { id: "drinks", name: "Bar", description: "Cold" }, 2, "drinks", false,
    );
  });

  it("adds the dish to the category that was chosen", async () => {
    mockAddMenuItem.mockRejectedValueOnce(conflict).mockResolvedValueOnce({ version: 3 });
    const drinks = { id: "drinks", name: "Drinks", description: "", items: [] };
    const { result } = renderLive([...mains(), drinks], [drinks, ...mains()]);
    act(() => result.current.setSelectedCategoryIndex(1));
    for (let i = 0; i < 2; i++) {
      await act(async () => {
        await result.current.handleAddItem(dish("", "Cola", 3));
      });
    }
    expect(mockAddMenuItem).toHaveBeenLastCalledWith(
      7, 0, expect.objectContaining({ name: "Cola" }), 2, "drinks", false,
    );
  });
});
