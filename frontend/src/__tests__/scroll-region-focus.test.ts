import fs from "fs";
import path from "path";

/**
 * A scroll area without anything focusable inside cannot be scrolled with the
 * keyboard. jsdom has no layout, so the browser rule (axe
 * scrollable-region-focusable) is kept here as a check of the source.
 */
const COMPONENTS = path.join(__dirname, "..", "components");
const read = (file: string) =>
  fs.readFileSync(path.join(COMPONENTS, file), "utf8");

describe("read-only scroll areas take keyboard focus", () => {
  it.each([
    ["business/inventory/ReorderListModal.tsx", 1],
    ["business/accounting/PayrollRunDetailDrawer.tsx", 1],
    ["business/accounting/PayrollRunFormDrawer.tsx", 1],
    ["business/accounting/WasteVarianceCard.tsx", 1],
    ["business/accounting/FoodCostTable.tsx", 1],
    ["business/MenuBuilder/MenuEngineeringMatrix.tsx", 1],
    ["dashboard/PaymentHistory.tsx", 1],
    ["dashboard/panels/ServiceTipsPanel.tsx", 1],
    ["business/CashRegisterDashboard.tsx", 3],
  ])("%s", (file, count) => {
    const regions = read(file).match(
      /role="region"\s+aria-label=\{[^\n]+\}\s+tabIndex=\{0\}\s+className="[^"]*overflow-x-auto/g,
    );
    expect(regions).toHaveLength(count);
  });

  it.each([
    "business/BillDetailsModal.tsx",
    "business/delivery/performance/DriverScorecardModal.tsx",
  ])("the dialog body of %s", (file) => {
    expect(read(file)).toMatch(
      /<ModalBody\s+role="region"\s+aria-label=\{[^\n]+\}\s+tabIndex=\{0\}/,
    );
  });

  it("the item cards of a new bill wrap instead of scrolling", () => {
    const source = read("business/BillCreator.tsx");
    expect(source).not.toContain('<CardBody className="p-3">');
    expect(source.match(/<CardBody className="overflow-visible p-3">/g)).toHaveLength(2);
  });
});
