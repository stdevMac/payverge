/**
 * A3b: inventory qty/cost fields keep intermediate decimals and show invalid
 * for negatives/garbage (not silent clamp on change).
 *
 * @jest-environment jsdom
 */
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import InventoryItemModal from "../InventoryItemModal";

jest.mock("@/api/inventory", () => ({
  inventoryApi: {
    createItem: jest.fn(),
    updateItem: jest.fn(),
  },
}));

import { inventoryApi } from "@/api/inventory";
import { getTranslation } from "@/i18n/getTranslation";
import { inventoryCostText, parseInventoryCost } from "../inventoryDecimal";

const t = (key: string) => {
  const map: Record<string, string> = {
    "itemForm.fields.currentQuantity": "Quantity",
    "itemForm.fields.reorderThreshold": "Reorder",
    "itemForm.fields.costPerUnit": "Cost",
    "itemForm.fields.sku": "SKU",
    "itemForm.fields.unit": "Unit",
    "itemForm.fields.category": "Category",
    "itemForm.unitDefault": "unit",
    "itemForm.active.title": "Active",
    "itemForm.active.description": "desc",
    "itemForm.cancel": "Cancel",
    "itemForm.updateButton": "Update",
    "itemForm.createButton": "Create",
    "itemForm.fields.name": "Name",
    "categoryAutocomplete.placeholder": "Cat",
    "errors.invalidCurrentQuantity": "Qty invalid",
    "errors.invalidReorderThreshold": "Reorder invalid",
    "errors.invalidCostPerUnit": "Cost invalid",
    "errors.invalidNumber": "Bad number",
    "errors.itemNameRequired": "Name required",
    "errors.itemNameWhitespace": "Name whitespace",
  };
  return map[key] || key;
};

function typeChars(el: HTMLElement, chars: string) {
  let acc = (el as HTMLInputElement).value || "";
  for (const ch of chars) {
    acc = acc + ch;
    fireEvent.change(el, { target: { value: acc } });
  }
}

describe("A3b InventoryItemModal DecimalInput fields", () => {
  it("keeps 2,5 while typing cost and clamps negative on blur", async () => {
    render(
      <InventoryItemModal
        isOpen
        onClose={jest.fn()}
        mode="create"
        initial={null}
        businessId={1}
        categories={[]}
        onSaved={jest.fn()}
        t={t}
      />,
    );
    const cost = await screen.findByTestId("inventory-cost-per-unit");
    fireEvent.change(cost, { target: { value: "" } });
    typeChars(cost, "2");
    typeChars(cost, ",");
    typeChars(cost, "5");
    expect((cost as HTMLInputElement).value).toBe("2,5");

    fireEvent.change(cost, { target: { value: "" } });
    typeChars(cost, "-3");
    await waitFor(() => {
      expect(cost).toHaveAttribute("aria-invalid", "true");
    });
    fireEvent.blur(cost);
    await waitFor(() => {
      expect((cost as HTMLInputElement).value).toBe("0");
    });
  });

  it.each([
    ["ARS", "1.500", "true"],
    ["CLP", "1.500", null],
    ["ARS", "0.1255", null],
  ])("in %s reads the cost %p (invalid: %p)", async (currency, typed, invalid) => {
    render(
      <InventoryItemModal
        isOpen
        onClose={jest.fn()}
        mode="create"
        initial={null}
        businessId={1}
        categories={[]}
        onSaved={jest.fn()}
        currency={currency}
        t={t}
      />,
    );
    const cost = await screen.findByTestId("inventory-cost-per-unit");
    fireEvent.change(cost, { target: { value: typed } });
    if (invalid) expect(cost).toHaveAttribute("aria-invalid", "true");
    else expect(cost).not.toHaveAttribute("aria-invalid", "true");
  });

  it.each([
    ["en", "1.375", "Write 1.3750 if it is a decimal or 1375 if it is thousands."],
    ["es", "1,375", "Escribe 1,3750 si es un decimal o 1375 si son miles."],
    ["es-AR", "1,375", "Escribí 1,3750 si es un decimal o 1375 si son miles."],
  ] as const)("in %s says how to write the cost %p", async (locale, typed, message) => {
    const createItem = inventoryApi.createItem as jest.Mock;
    createItem.mockReset().mockResolvedValue({});
    render(
      <InventoryItemModal
        isOpen
        onClose={jest.fn()}
        mode="create"
        initial={null}
        businessId={1}
        categories={[]}
        onSaved={jest.fn()}
        currency="EUR"
        t={(key, params) =>
          getTranslation(
            `businessDashboard.inventoryManager.${key}`,
            locale,
            params,
          ) as string
        }
      />,
    );
    const save = getTranslation(
      "businessDashboard.inventoryManager.itemForm.createButton",
      locale,
    ) as string;
    const name = getTranslation(
      "businessDashboard.inventoryManager.itemForm.fields.name",
      locale,
    ) as string;
    fireEvent.change(screen.getByLabelText(name, { exact: false }), {
      target: { value: "Flour" },
    });
    const cost = await screen.findByTestId("inventory-cost-per-unit");
    fireEvent.change(cost, { target: { value: typed } });
    expect(screen.getByText(message, { exact: false })).toBeInTheDocument();

    // Save explains it too, instead of the generic "not a number" text.
    fireEvent.click(screen.getByText(save));
    await waitFor(() =>
      expect(screen.getAllByText(message, { exact: false })).toHaveLength(2),
    );
    expect(createItem).not.toHaveBeenCalled();

    fireEvent.change(cost, { target: { value: `${typed}0` } });
    fireEvent.blur(cost);
    expect(cost).not.toHaveAttribute("aria-invalid", "true");
    fireEvent.click(screen.getByText(save));
    await waitFor(() =>
      expect(createItem).toHaveBeenCalledWith(
        1,
        expect.objectContaining({ cost_per_unit: 1.375 }),
      ),
    );
  });

  it("shows a stored 1.125 so that saving keeps it", () => {
    expect(inventoryCostText(1.125)).toBe("1.1250");
    expect(parseInventoryCost(inventoryCostText(1.125), "CLP")).toBe(1.125);
    expect(inventoryCostText(12.5)).toBe("12.5");
  });

  it("quantity rejects garbage with aria-invalid", async () => {
    render(
      <InventoryItemModal
        isOpen
        onClose={jest.fn()}
        mode="create"
        initial={null}
        businessId={1}
        categories={[]}
        onSaved={jest.fn()}
        t={t}
      />,
    );
    const qty = await screen.findByTestId("inventory-current-quantity");
    fireEvent.change(qty, { target: { value: "" } });
    typeChars(qty, "abc");
    await waitFor(() => {
      expect(qty).toHaveAttribute("aria-invalid", "true");
    });
    expect((qty as HTMLInputElement).value).toBe("abc");
  });
});
