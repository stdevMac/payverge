import { localizeBackendError } from "../deliveryGuestLocalization";

const t = (key: string, params?: Record<string, string | number>) =>
  params ? `${key}:${params.name}` : key;

it("names the dish of which there is not enough left", () => {
  expect(
    localizeBackendError(
      "not enough of menu item 'Chef's zone minimum' left for this quantity",
      t,
    ),
  ).toBe("menu.orderErrorInsufficientStockNamed:Chef's zone minimum");
  expect(localizeBackendError("menu item 'X' is currently unavailable", t)).toBe(
    "menu.orderErrorItemUnavailableGeneric",
  );
});
