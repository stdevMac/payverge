import type { BillHistoryEvent } from "@/api/bills";
import { guestTableName } from "@/lib/tableLabel";

/**
 * What a "bill.updated" entry of the bill history says. Only a change of the
 * items carries counts; a move, a merge or a changed total does not.
 */
export function billUpdatedCopy(
  entry: Pick<BillHistoryEvent, "details" | "reason">,
  tString: (key: string) => string,
): { title: string; body: string } {
  const details = entry.details ?? {};
  if (details.items_before != null || details.items_after != null) {
    return {
      title: tString("history.events.billUpdated"),
      body: tString("history.events.billUpdatedDescription")
        .replace("{before}", String(details.items_before ?? 0))
        .replace("{after}", String(details.items_after ?? 0)),
    };
  }

  const table = (key: string) =>
    typeof details[key] === "string" && details[key]
      ? guestTableName(tString("table"), details[key])
      : "";
  if (
    details.source === "live_view_transfer" ||
    details.source === "live_view_merge_transfer"
  ) {
    const from = table("from_table_name");
    const to = table("to_table_name");
    return {
      title: tString("history.events.billMoved"),
      body:
        from && to
          ? tString("history.events.billMovedDescription")
              .replace("{from}", () => from)
              .replace("{to}", () => to)
          : "",
    };
  }
  if (details.source === "live_view_merge") {
    const from = table("merged_from_table_name");
    return {
      title: tString("history.events.billMerged"),
      body: from
        ? tString("history.events.billMergedDescription").replace(
            "{table}",
            () => from,
          )
        : "",
    };
  }
  return {
    title: tString("history.events.billChanged"),
    body: entry.reason?.trim() ?? "",
  };
}
