/** @jest-environment jsdom */
import React from "react";
import { renderHook, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { businessApi } from "@/api/business";
import { projectMenuOrderability, useSharedMenu } from "./useSharedMenu";
import type { MenuCategory } from "@/api/business";
import { asDollars } from "@/types/money";

describe("projectMenuOrderability (L3-16)", () => {
  it("stamps inventory_out onto items so the picker can exclude them", () => {
    const cats: MenuCategory[] = [
      {
        name: "Mains",
        description: "",
        items: [
          { id: "steak", name: "Steak", description: "", price: asDollars(20), is_available: true },
          { id: "soup", name: "Soup", description: "", price: asDollars(8), is_available: true },
        ],
      },
    ];
    const projected = projectMenuOrderability(cats, {
      steak: { state: "inventory_out", orderable: false },
      soup: { state: "available", orderable: true },
    });
    expect(projected[0].items[0].is_available).toBe(false);
    expect(projected[0].items[0].orderability_state).toBe("inventory_out");
    expect(projected[0].items[1].is_available).toBe(true);
  });
});

describe("useSharedMenu", () => {
  it("shows the cached menu and reloads it each time a tab opens", async () => {
    const menuWith = (...names: string[]) => ({
      version: 1,
      parsed_categories: [
        { id: "c", name: "Mains", items: names.map((name) => ({ id: name, name, price: 5 })) },
      ],
    });
    const getMenu = jest
      .spyOn(businessApi, "getMenu")
      .mockResolvedValueOnce(menuWith("Steak") as never)
      .mockResolvedValueOnce(menuWith("Steak", "Soup") as never);
    const client = new QueryClient();
    const wrapper = ({ children }: { children: React.ReactNode }) =>
      React.createElement(QueryClientProvider, { client }, children);
    const names = (data?: MenuCategory[]) => data?.[0].items.map((i) => i.name);

    const first = renderHook(() => useSharedMenu(1), { wrapper });
    await waitFor(() => expect(names(first.result.current.data)).toEqual(["Steak"]));
    first.unmount();

    const second = renderHook(() => useSharedMenu(1), { wrapper });
    expect(names(second.result.current.data)).toEqual(["Steak"]);
    await waitFor(() => expect(names(second.result.current.data)).toEqual(["Steak", "Soup"]));
    expect(getMenu).toHaveBeenCalledTimes(2);
    client.clear();
  });
});
