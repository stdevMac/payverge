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

it("names the dish with an option still to choose, whatever its name contains", () => {
  expect(
    localizeBackendError("'Size' must be chosen for 'Calzone minimum'", t),
  ).toBe("menu.orderErrorOptionRequired:Calzone minimum");
});

it("says that a chosen extra is gone", () => {
  expect(
    localizeBackendError("option 'Zone sauce' not found for menu item 'Pie'", t),
  ).toBe("menu.orderErrorOptionNotFound");
});
