/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen } from "@testing-library/react";

jest.mock("@/api/bills", () => ({ adjustBillItem: jest.fn() }));
jest.mock("@/api/business", () => ({
  getMenu: jest.fn().mockResolvedValue({ categories: [] }),
}));
jest.mock("../managerPin", () => ({
  useWithManagerPin: () => ({ withManagerPin: jest.fn() }),
}));
jest.mock("../ItemCustomizer", () => ({ ItemCustomizer: () => null }));

import { BillItemEditor } from "../BillItemEditor";

it("says the kitchen gets nothing from here and leads to the order form", async () => {
  const onAddDishes = jest.fn();
  render(
    <BillItemEditor
      billId={99}
      businessId={42}
      currentItems={[]}
      onItemsChanged={jest.fn()}
      onAddDishes={onAddDishes}
      tString={(key) => key}
      currency="USD"
    />,
  );
  expect(
    await screen.findByTestId("bill-item-editor-not-sent"),
  ).toHaveTextContent("editItems.notSentToKitchen");
  fireEvent.click(screen.getByText("buttons.addDishes"));
  expect(onAddDishes).toHaveBeenCalled();
});
