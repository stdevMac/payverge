/** @jest-environment jsdom */
/**
 * The add and edit dialogs share one item form. An AI photo that finishes
 * after the operator moved to another dish must not land on that dish.
 */
import React from "react";
import { act, render, waitFor } from "@testing-library/react";

jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({ isStaffUser: false }),
}));
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => ({ permissions: [] }),
}));
const mockSetError = jest.fn();
const mockGeneratePhoto = jest.fn();
const mockEditModalProps = jest.fn();
const mockMenuListProps = jest.fn();

jest.mock("../hooks/useMenuData", () => ({
  useMenuData: () => ({
    menu: [
      {
        id: "c1",
        name: "Mains",
        description: "",
        items: [
          { id: "a", name: "Dish A", price: 5, images: ["a.jpg"] },
          { id: "b", name: "Dish B", price: 6, images: ["b.jpg"] },
        ],
      },
    ],
    setMenu: jest.fn(),
    menuVersion: 1,
    setMenuVersion: jest.fn(),
    isLoading: false,
    error: null,
    setError: mockSetError,
    defaultCurrency: "USD",
    loadMenu: jest.fn(),
    tString: (k: string, params?: Record<string, unknown>) =>
      params ? `${k} ${JSON.stringify(params)}` : k,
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
    handleGeneratePhoto: () => mockGeneratePhoto(),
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
  inventoryApi: { getSummary: jest.fn().mockResolvedValue(null) },
}));

// Stub the heavy child components.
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
jest.mock("../../modals/EditItemModal", () => ({
  __esModule: true,
  default: (props: Record<string, unknown>) => {
    mockEditModalProps(props);
    return null;
  },
}));
const mockConfirmProps = jest.fn();
jest.mock("../../modals/ConfirmationModal", () => ({
  __esModule: true,
  default: (props: unknown) => {
    mockConfirmProps(props);
    return null;
  },
}));

import MenuBuilder from "../index";

type EditProps = {
  itemName: string;
  onGeneratePhoto: (name: string, description: string) => Promise<string | null>;
  itemImages: string[];
  setItemImages: (images: string[]) => void;
  onUploadStart: () => (url: string | null) => void;
  isUploading: boolean;
};
const editModal = () => mockEditModalProps.mock.calls.at(-1)![0] as EditProps;
const editItem = (index: number) =>
  act(() => mockMenuListProps.mock.calls.at(-1)![0].handleEditItem(0, index));

/** Starts a photo for Dish A; returns its result and a way to finish it. */
const startPhotoForDishA = async () => {
  render(<MenuBuilder businessId={1} />);
  await waitFor(() => expect(mockMenuListProps).toHaveBeenCalled());
  editItem(0);
  expect(editModal().itemName).toBe("Dish A");
  let finish: (url: string) => void = () => {};
  mockGeneratePhoto.mockReturnValue(
    new Promise<string>((resolve) => {
      finish = resolve;
    }),
  );
  const result = editModal().onGeneratePhoto("Dish A", "");
  return { result, finish };
};

it("hands the photo to the dish it was made for", async () => {
  const { result, finish } = await startPhotoForDishA();
  finish("new.jpg");
  await expect(result).resolves.toBe("new.jpg");
});

it("drops the photo when another dish is open by then", async () => {
  const { result, finish } = await startPhotoForDishA();
  editItem(1);
  expect(editModal().itemName).toBe("Dish B");
  finish("new.jpg");
  await expect(result).resolves.toBeNull();
});

describe("uploaded photos", () => {
  const openDishA = async () => {
    render(<MenuBuilder businessId={1} />);
    await waitFor(() => expect(mockMenuListProps).toHaveBeenCalled());
    editItem(0);
  };
  const startUpload = () => {
    let finish!: (url: string | null) => void;
    act(() => {
      finish = editModal().onUploadStart();
    });
    return finish;
  };

  it("adds the photo to the images as they are when the upload ends", async () => {
    await openDishA();
    const finish = startUpload();
    expect(editModal().isUploading).toBe(true);
    act(() => editModal().setItemImages([])); // removed meanwhile
    act(() => finish("new.jpg"));
    expect(editModal().itemImages).toEqual(["new.jpg"]);
    expect(editModal().isUploading).toBe(false);
  });

  it("leaves another dish alone", async () => {
    await openDishA();
    const finish = startUpload();
    editItem(1);
    expect(editModal().isUploading).toBe(false);
    act(() => finish("new.jpg"));
    expect(editModal().itemName).toBe("Dish B");
    expect(editModal().itemImages).toEqual(["b.jpg"]);
    expect(editModal().isUploading).toBe(false);
  });

  it("frees Save after a failed upload", async () => {
    await openDishA();
    const finish = startUpload();
    act(() => finish(null));
    expect(editModal().itemImages).toEqual(["a.jpg"]);
    expect(editModal().isUploading).toBe(false);
  });
});

it("names what is about to be deleted, with the number of dishes", async () => {
  render(<MenuBuilder businessId={1} />);
  await waitFor(() => expect(mockMenuListProps).toHaveBeenCalled());
  const list = () => mockMenuListProps.mock.calls.at(-1)![0];
  const question = () => JSON.stringify(mockConfirmProps.mock.calls.at(-1)![0]);
  act(() => list().handleDeleteItem(0, 1));
  await waitFor(() => expect(question()).toContain("Dish B"));
  act(() => list().handleDeleteCategory(0));
  await waitFor(() => expect(question()).toContain("confirmDelete_other"));
  expect(question()).toContain("Mains");
  expect(question()).toContain("2");
});
