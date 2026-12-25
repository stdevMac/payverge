/** @jest-environment jsdom */
import { act, renderHook, waitFor } from "@testing-library/react";
import { useOriginalMenuTexts } from "./useOriginalMenuTexts";

const menu = {
  categories: [
    { name: "", items: [{ id: "d1", name: "Milanesa", description: "de carne" }] },
  ],
  bundles: [{ id: 4, name: "Combo casa", description: "" }],
} as never;

it("loads the restaurant's own names once, only when asked", async () => {
  const load = jest.fn().mockResolvedValue(menu);
  const { result, rerender } = renderHook(
    ({ active }) => useOriginalMenuTexts({ active, scope: "T1", load }),
    { initialProps: { active: false } },
  );
  expect(load).not.toHaveBeenCalled();
  rerender({ active: true });
  await waitFor(() => expect(result.current).not.toBeNull());
  expect(result.current?.get("d1")).toEqual(["Milanesa", "de carne"]);
  expect(result.current?.get("bundle:4")).toEqual(["Combo casa", ""]);
  rerender({ active: false });
  rerender({ active: true });
  expect(load).toHaveBeenCalledTimes(1);
});

it("keeps the search working when the load fails, and tries again", async () => {
  const load = jest.fn().mockRejectedValueOnce(new Error("offline")).mockResolvedValue(menu);
  const { result, rerender } = renderHook(
    ({ active }) => useOriginalMenuTexts({ active, scope: "T1", load }),
    { initialProps: { active: true } },
  );
  await act(async () => {});
  expect(result.current).toBeNull();
  rerender({ active: false });
  rerender({ active: true });
  await waitFor(() => expect(result.current?.has("d1")).toBe(true));
});
