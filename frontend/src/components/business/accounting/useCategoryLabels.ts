"use client";

import { useCallback, useEffect, useState } from "react";
import {
  accountingApi,
  type AccountingCategoriesResponse,
  type AccountingCategoryRow,
} from "@/api/accounting";
import { formatCategoryLabel } from "./accountingShared";
import {
  allEntryCategories,
  expenseCategories,
  incomeCategories,
} from "./categories";

type EntryType = "income" | "expense";

function isDefaultCategory(key: string, entryType?: string): boolean {
  const defaults: readonly string[] =
    entryType === "income"
      ? incomeCategories
      : entryType === "expense"
        ? expenseCategories
        : allEntryCategories;
  return defaults.includes(key);
}

/** Names the venue gave its own categories, by key. A built-in key keeps its translation. */
export function customCategoryNames(
  res: AccountingCategoriesResponse,
  entryType: EntryType,
): Record<string, string> {
  return Object.fromEntries(
    (res.custom || [])
      .filter((c) => c.label && !isDefaultCategory(c.key, entryType))
      .map((c) => [c.key, c.label]),
  );
}

/**
 * Category names for ledger rows and reports: translated built-in ones, and the
 * venue's own label for custom ones, archived ones included.
 */
export function useCategoryLabels(
  businessId: string | number,
  t: (key: string) => string,
) {
  const [custom, setCustom] = useState<AccountingCategoryRow[]>([]);
  const [version, setVersion] = useState(0);

  useEffect(() => {
    let cancelled = false;
    void accountingApi
      .listAccountingCategories(String(businessId), undefined, {
        includeInactive: true,
      })
      .then((res) => {
        if (!cancelled) setCustom(res.custom || []);
      })
      .catch(() => {
        /* custom categories fall back to their key */
      });
    return () => {
      cancelled = true;
    };
  }, [businessId, version]);

  const labelFor = useCallback(
    (key: string, entryType?: EntryType) => {
      const row = isDefaultCategory(key, entryType)
        ? undefined
        : custom.find(
            (c) => c.key === key && (!entryType || c.entry_type === entryType),
          );
      return row?.label || formatCategoryLabel(key, t);
    },
    [custom, t],
  );
  const reload = useCallback(() => setVersion((v) => v + 1), []);

  return { custom, labelFor, reload };
}
