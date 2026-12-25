import { billUpdatedCopy } from "./billUpdatedCopy";
import en from "@/i18n/messages/en/billManager.json";

const tString = (key: string) =>
  key
    .split(".")
    .reduce<unknown>((node, part) => (node as Record<string, unknown>)[part], en) as string;

const copy = (details: Record<string, unknown>, reason = "") =>
  billUpdatedCopy({ details, reason }, tString);

it("keeps the counts of an edit", () => {
  expect(copy({ items_before: 2, items_after: 0 })).toEqual({
    title: "Bill items updated",
    body: "Items changed from 2 to 0.",
  });
});

it.each(["live_view_transfer", "live_view_merge_transfer"])(
  "says where a bill went for %s",
  (source) => {
    expect(
      copy({ source, from_table_name: "Table 5", to_table_name: "Patio $1" }),
    ).toEqual({
      title: "Moved to another table",
      body: "From Table 5 to Patio $1.",
    });
    // An entry from before the names were kept.
    expect(copy({ source, from_table_id: 5, to_table_id: 2 })).toEqual({
      title: "Moved to another table",
      body: "",
    });
  },
);

it("names the table of a merged bill", () => {
  expect(
    copy({ source: "live_view_merge", merged_from_table_name: "2" }),
  ).toEqual({
    title: "Merged with another table",
    body: "The bill of Table 2 was added to this one.",
  });
});

it("says why when only the total changed", () => {
  expect(copy({ total_before: 10, total_after: 8 }, "Delivery called off")).toEqual({
    title: "Bill updated",
    body: "Delivery called off",
  });
});
