/**
 * Components that prefix their keys (t("x") -> "namespace.x") are not covered
 * by operator-key-existence. These had keys that no catalog carried, so the
 * screen showed an English-looking identifier in every language.
 */
import fs from "fs";
import path from "path";
import { messages } from "../../getTranslation";

const COMPONENTS = path.resolve(__dirname, "../../../components/business");
const LOCALES = ["en", "es", "es-AR"] as const;

function resolve(locale: (typeof LOCALES)[number], key: string): unknown {
  return key
    .split(".")
    .reduce<unknown>(
      (node, part) => (node as Record<string, unknown> | undefined)?.[part],
      messages[locale],
    );
}

function missing(keys: string[]): string[] {
  return LOCALES.flatMap((locale) =>
    keys
      .filter((key) => typeof resolve(locale, key) !== "string")
      .map((key) => `${locale}: ${key}`),
  );
}

const plugins = "businessDashboard.dashboard.pluginManager.config";

describe("prefixed operator keys", () => {
  it.each([
    ["BusinessSettings.tsx", "tString", "businessSettings"],
    ["ItemCustomizer.tsx", "tString", "itemCustomizer"],
    ["GoogleBusinessSearch.tsx", "tString", "googleBusinessSearch"],
    [
      "accounting/PayrollRunFormDrawer.tsx",
      "t",
      "businessDashboard.accountingDashboard",
    ],
    ["plugins/TelegramConfig.tsx", "t", `${plugins}.telegram`],
    ["plugins/TelegramConfig.tsx", "tCommon", plugins],
    ["tables/TablesLiveMap.tsx", "t", "spacesTables"],
  ])("%s: every literal %s() key exists", (file, fn, prefix) => {
    const source = fs.readFileSync(path.join(COMPONENTS, file), "utf8");
    const calls = new RegExp(`\\b${fn}\\(\\s*["']([\\w.-]+)["']`, "g");
    const keys = [...source.matchAll(calls)].map((m) => `${prefix}.${m[1]}`);
    expect(keys.length).toBeGreaterThan(0);
    expect(missing(keys)).toEqual([]);
  });

  // Values the backend sends and the screen turns into a key.
  it.each([
    [
      "billManager.billStatuses",
      ["open", "partial", "paid", "closed", "voided", "abandoned"],
    ],
    [
      "businessSettings.notifications.operationalTypes",
      ["report_delivery_failed"],
    ],
    [
      "businessDashboard.dashboard.salesOverview.paymentMethods",
      ["crypto", "cross_chain", "card", "cash", "wallet", "other"],
    ],
    [
      "businessDashboard.dashboard.staffManagement.rbac.recentActivity.actions",
      [
        "coverage_claimed",
        "coverage_swap_requested",
        "coverage_accepted",
        "coverage_decided",
        "coverage_cancelled",
        "timeoff_decided",
        "announcement_deleted",
        "timeentry_approved",
        "timeentry_rejected",
        "timeentry_edited",
      ],
    ],
  ])("%s has a label for every backend value", (prefix, values) => {
    expect(missing(values.map((value) => `${prefix}.${value}`))).toEqual([]);
  });

  it("uses voseo for the es-AR form errors", () => {
    expect(
      resolve(
        "es-AR",
        "businessDashboard.accountingDashboard.payrollForm.errors.grossRequired",
      ),
    ).toMatch(/^Ingresá/);
    expect(
      resolve("es-AR", "businessSettings.messages.fixValidationErrors"),
    ).toMatch(/^Corregí/);
  });
});
