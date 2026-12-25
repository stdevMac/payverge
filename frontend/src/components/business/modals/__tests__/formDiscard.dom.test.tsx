/** @jest-environment jsdom */
/** Every way out of a dish or category form asks before it loses typed text. */
import React, { useState } from "react";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

jest.mock("@/api/uploads", () => ({ uploadFile: jest.fn() }));
jest.mock("../../TagSelector", () => ({ __esModule: true, default: () => null }));

import AddItemModal from "../AddItemModal";
import EditItemModal from "../EditItemModal";
import AddCategoryModal from "../AddCategoryModal";
import EditCategoryModal from "../EditCategoryModal";

const noop = () => undefined;
const menu = [{ id: "c1", name: "Mains", description: "", items: [] }];

function useDishProps(name: string, price: string) {
  const [itemName, setItemName] = useState(name);
  const [itemPrice, setItemPrice] = useState(price);
  return {
    selectedCategoryIndex: 0,
    menu,
    itemName,
    setItemName,
    itemPrice,
    setItemPrice,
    itemDescription: "",
    setItemDescription: noop,
    itemCogs: "",
    setItemCogs: noop,
    defaultCurrency: "USD",
    itemImages: [],
    setItemImages: noop,
    onUploadStart: () => noop,
    itemAvailable: true,
    setItemAvailable: noop,
    businessId: 1,
    itemOptions: [],
    newOptionName: "",
    setNewOptionName: noop,
    newOptionPrice: "",
    setNewOptionPrice: noop,
    onAddOption: noop,
    onRemoveOption: noop,
    itemAllergens: [],
    newAllergen: "",
    setNewAllergen: noop,
    onAddAllergen: noop,
    onRemoveAllergen: noop,
    itemDietaryTags: [],
    newDietaryTag: "",
    setNewDietaryTag: noop,
    onAddDietaryTag: noop,
    onRemoveDietaryTag: noop,
    onResetForm: noop,
    tString: (key: string) => key,
  };
}

interface HostProps {
  isOpen: boolean;
  onOpenChange: () => void;
}
const AddDish = (host: HostProps) => (
  <AddItemModal {...useDishProps("", "")} {...host} onAddItem={noop} />
);
const EditDish = (host: HostProps) => (
  <EditItemModal {...useDishProps("Soup", "8.00")} {...host} onUpdateItem={noop} />
);
function useCategoryProps(name: string) {
  const [categoryName, setCategoryName] = useState(name);
  return {
    categoryName,
    setCategoryName,
    categoryDescription: "",
    setCategoryDescription: noop,
    onResetForm: noop,
    tString: (key: string) => key,
  };
}
const AddCategory = (host: HostProps) => (
  <AddCategoryModal {...useCategoryProps("")} {...host} onAddCategory={noop} />
);
const EditCategory = (host: HostProps) => (
  <EditCategoryModal {...useCategoryProps("Mains")} {...host} onUpdateCategory={noop} />
);

const forms = {
  "add dish": [AddDish, "items.itemName"],
  "edit dish": [EditDish, "items.itemName"],
  "add category": [AddCategory, "categories.categoryName"],
  "edit category": [EditCategory, "categories.categoryName"],
} as const;

type User = ReturnType<typeof userEvent.setup>;
const exits: Record<string, (user: User) => Promise<void>> = {
  "outside tap": async (user) => {
    // NextUI's wrapper around the dialog is what a tap beside it lands on.
    await user.click(screen.getByRole("dialog").parentElement!);
  },
  X: async (user) => {
    await user.click(screen.getByRole("button", { name: "Close" }));
  },
  Cancel: async (user) => {
    await user.click(screen.getByRole("button", { name: "buttons.cancel" }));
  },
  Escape: async (user) => {
    await user.keyboard("{Escape}");
  },
  Back: async () => {
    await act(async () => {
      window.history.back();
      await new Promise((resolve) => setTimeout(resolve, 50));
    });
  },
};

function setup(form: keyof typeof forms) {
  const [Form, label] = forms[form];
  const onClosed = jest.fn();
  function Host() {
    const [isOpen, setIsOpen] = useState(true);
    return (
      <Form
        isOpen={isOpen}
        onOpenChange={() => {
          onClosed();
          setIsOpen(false);
        }}
      />
    );
  }
  render(<Host />);
  const field = () =>
    screen.getByRole("textbox", { name: new RegExp(`^${label}`) });
  return { user: userEvent.setup(), field, onClosed };
}

// Leaves the history entry of a closed dialog behind before the next test.
afterEach(async () => {
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 50));
  });
});

describe.each(Object.keys(forms) as (keyof typeof forms)[])("%s", (form) => {
  it.each(Object.keys(exits))("%s asks first and keeps the text", async (exit) => {
    const { user, field, onClosed } = setup(form);
    await user.type(field(), "Milanesa");
    await exits[exit](user);

    const keep = await screen.findByRole("button", { name: "discard.keep" });
    expect(onClosed).not.toHaveBeenCalled();
    await user.click(keep);
    await waitFor(() =>
      expect(screen.queryByText("discard.keep")).not.toBeInTheDocument(),
    );
    expect((field() as HTMLInputElement).value).toContain("Milanesa");
  });

  it.each(Object.keys(exits))("%s closes an untouched form at once", async (exit) => {
    const { user, onClosed } = setup(form);
    await exits[exit](user);
    await waitFor(() => expect(onClosed).toHaveBeenCalledTimes(1));
    expect(screen.queryByText("discard.keep")).not.toBeInTheDocument();
  });

  it("closes once discarding is confirmed", async () => {
    const { user, field, onClosed } = setup(form);
    await user.type(field(), "x");
    await user.keyboard("{Escape}");
    await user.click(await screen.findByRole("button", { name: "discard.confirm" }));
    await waitFor(() => expect(onClosed).toHaveBeenCalledTimes(1));
  });
});

it("stays open while the dish is being saved", async () => {
  const onClosed = jest.fn();
  const Saving = () => (
    <AddItemModal
      {...useDishProps("Soup", "8")}
      isOpen
      isSaving
      onOpenChange={onClosed}
      onAddItem={noop}
    />
  );
  render(<Saving />);
  const user = userEvent.setup();
  await exits.Escape(user);
  await exits.Cancel(user);
  await exits.Back(user);
  expect(onClosed).not.toHaveBeenCalled();
  expect(screen.queryByText("discard.keep")).not.toBeInTheDocument();
});

it("asks before it drops a photo that is still uploading", async () => {
  const onClosed = jest.fn();
  const Uploading = () => (
    <AddItemModal
      {...useDishProps("", "")}
      isOpen
      isUploading
      onOpenChange={onClosed}
      onAddItem={noop}
    />
  );
  render(<Uploading />);
  await exits.Escape(userEvent.setup());
  expect(await screen.findByText("discard.keep")).toBeInTheDocument();
  expect(onClosed).not.toHaveBeenCalled();
});
