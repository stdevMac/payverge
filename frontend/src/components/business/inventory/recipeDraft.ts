import { inventoryCostText, parseInventoryDecimal } from "./inventoryDecimal";

export interface RecipeDraftRow {
  inventoryItemId: string;
  quantityRequired: string;
}

export const blankRecipeRow = (): RecipeDraftRow => ({
  inventoryItemId: "",
  quantityRequired: "1",
});

export const sameRecipeRows = (
  a: RecipeDraftRow[],
  b: RecipeDraftRow[],
): boolean =>
  a.length === b.length &&
  a.every(
    (row, i) =>
      row.inventoryItemId === b[i].inventoryItemId &&
      row.quantityRequired === b[i].quantityRequired,
  );

/** The typed rows with their numbers written for another language or currency. */
export const rewriteRecipeRows = (
  rows: RecipeDraftRow[],
  locale: string,
  currency: string,
): RecipeDraftRow[] =>
  rows.map((row) => {
    const quantity = parseInventoryDecimal(row.quantityRequired);
    return quantity === null
      ? row
      : {
          ...row,
          quantityRequired: inventoryCostText(quantity, locale, currency),
        };
  });
