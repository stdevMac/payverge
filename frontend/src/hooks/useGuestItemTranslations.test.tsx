/** @jest-environment jsdom */
import { renderHook, waitFor } from "@testing-library/react";
import { getGuestMenuTranslations } from "@/api/currency";
import { resolveBillItemTranslatedName } from "@/components/guest/billItemTranslation";
import { useGuestItemTranslations } from "./useGuestItemTranslations";

jest.mock("@/api/currency", () => ({ getGuestMenuTranslations: jest.fn() }));
const read = getGuestMenuTranslations as jest.Mock;

const line = (menu_item_id: string, name: string) =>
  ({ id: `line-${menu_item_id}`, menu_item_id, name }) as never;

beforeEach(() => {
  read.mockReset().mockImplementation(async (_table: string, language: string) => ({
    translations: {
      menu_item:
        language === "en"
          ? { m1: { name: "Grilled provoleta cheese" }, m2: { name: "Flan" } }
          : { m2: { name: "Karamellpudding" }, m3: { name: " " } },
    },
  }));
});

it("uses English, as the menu does, when the guest's language has no name", async () => {
  const { result } = renderHook(() => useGuestItemTranslations("T1", "de", "es"));
  await waitFor(() =>
    expect(resolveBillItemTranslatedName(line("m1", "Provoleta"), result.current)).toBe(
      "Grilled provoleta cheese",
    ),
  );
  expect(resolveBillItemTranslatedName(line("m2", "Flan casero"), result.current)).toBe(
    "Karamellpudding",
  );
  expect(resolveBillItemTranslatedName(line("m3", "Sopa"), result.current)).toBe("Sopa");
});

it.each([
  ["the venue writes in the guest's language", "es", "es-AR"],
  ["the venue writes in English", "de", "en"],
  ["the guest reads English", "en", "es"],
  ["the venue's language is unknown", "de", undefined],
])("reads one language only when %s", async (_, language, venue) => {
  const { result } = renderHook(() => useGuestItemTranslations("T1", language, venue));
  await waitFor(() => expect(result.current).not.toEqual({}));
  expect(read.mock.calls).toEqual([["T1", language]]);
});

it("keeps the guest's names when English cannot be read, and loads nothing without a language", async () => {
  jest.spyOn(console, "warn").mockImplementation(() => undefined);
  const { result: idle } = renderHook(() => useGuestItemTranslations("T1", undefined, "es"));
  expect(idle.current).toEqual({});
  expect(read).not.toHaveBeenCalled();

  const answer = read.getMockImplementation()!;
  read.mockImplementation((table, language) =>
    language === "en" ? Promise.reject(new Error("429")) : answer(table, language),
  );
  const { result } = renderHook(() => useGuestItemTranslations("T1", "de", "es"));
  await waitFor(() => expect(result.current.m2?.name).toBe("Karamellpudding"));
});
