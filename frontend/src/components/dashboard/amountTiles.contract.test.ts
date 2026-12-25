import fs from "fs";
import path from "path";

/**
 * Rows of big amounts let the browser choose how many fit. A fixed number of
 * columns cut "ARS 3.199.800,00" on phones and in the venue dashboard.
 */
it.each([
  "dashboard/BusinessOverviewPanel.tsx",
  "dashboard/LiveBills.tsx",
  "dashboard/PaymentHistory.tsx",
  "dashboard/panels/MenuPanel.tsx",
  "dashboard/panels/RevenuePanel.tsx",
  "dashboard/panels/ServiceTipsPanel.tsx",
  "business/BillDisplayMode.tsx",
  "business/InventoryManager.tsx",
  "business/accounting/OverviewTab.tsx",
])("%s fits its amounts at any width", (file) => {
  const code = fs.readFileSync(path.join("src/components", file), "utf8");
  expect(code).toContain("grid-cols-[repeat(auto-fit,minmax(min(100%,");
});
