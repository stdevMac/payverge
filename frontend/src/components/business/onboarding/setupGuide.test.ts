import type { SetupStatusResponse } from "@/api/onboarding";
import {
  missingRequiredSteps,
  resolveGuideView,
  resolveServiceProgress,
  type GuideInputs,
} from "./setupGuide";

function status(
  overrides: Partial<SetupStatusResponse> = {},
  done = { menu: true, tables: true, business_profile: true },
): SetupStatusResponse {
  return {
    steps: {
      business_profile: {
        done: done.business_profile,
        has_name: true,
        has_address: true,
        has_currency: true,
      },
      tables: { done: done.tables, count: 1 },
      menu: { done: done.menu, categories: 1, items: 1 },
      staff: { done: false, count: 0 },
      payment: { done: false, count: 0 },
    },
    completed_count: 3,
    total_count: 5,
    required_done: done.menu && done.tables && done.business_profile,
    all_done: false,
    ...overrides,
  } as SetupStatusResponse;
}

const NOW = Date.parse("2026-12-24T12:00:00Z");
const view = (inputs: Partial<GuideInputs> & { status: SetupStatusResponse }) =>
  resolveGuideView({
    reopened: false,
    hiddenForToday: false,
    dismissed: false,
    serviceSeen: false,
    completedAt: "2020-01-01T00:00:00Z",
    now: NOW,
    ...inputs,
  });

const incomplete = status(
  {},
  { menu: false, tables: true, business_profile: false },
);

it("names missing steps in the guide's order", () => {
  expect(missingRequiredSteps(incomplete)).toEqual([
    "menu",
    "business_profile",
  ]);
  expect(missingRequiredSteps(status())).toEqual([]);
});

describe("resolveGuideView", () => {
  const unpaid = status({ has_first_order: false, has_first_paid_bill: false });
  const paid = status({ has_first_order: true, has_first_paid_bill: true });

  it.each([
    ["steps missing", { status: incomplete }, "setup"],
    [
      "hidden for today",
      { status: incomplete, hiddenForToday: true },
      "hidden",
    ],
    [
      "reopened while hidden",
      { status: incomplete, hiddenForToday: true, reopened: true },
      "setup",
    ],
    [
      "live card dismissed earlier, a step now missing",
      { status: incomplete, dismissed: true },
      "setup",
    ],
    ["no payment yet, years later", { status: unpaid }, "service"],
    ["dismissed", { status: unpaid, dismissed: true }, "hidden"],
    ["reopened after finishing", { status: paid, reopened: true }, "complete"],
    ["paid, guide followed here", { status: paid, serviceSeen: true }, "paid"],
    ["paid, guide never shown here", { status: paid }, "hidden"],
    [
      "paid only by a failed lookup",
      { status: status({ has_first_paid_bill: true }), serviceSeen: true },
      "hidden",
    ],
    ["unknown payment, old venue", { status: status() }, "hidden"],
    [
      "unknown payment, just finished",
      { status: status(), completedAt: "2026-12-24T08:00:00Z" },
      "service",
    ],
    [
      "unknown payment, never completed",
      { status: status(), completedAt: null },
      "hidden",
    ],
  ] as const)("%s", (_name, inputs, expected) => {
    expect(view(inputs)).toBe(expected);
  });
});

describe("resolveServiceProgress", () => {
  const at = { qrOpened: false, ordersAwaitingApproval: 0 };

  it.each([
    [
      "nothing yet",
      { has_first_order: false, has_first_paid_bill: false },
      at,
      ["todo", "todo", "todo", "print"],
    ],
    [
      "codes printed",
      { has_first_order: false, has_first_paid_bill: false },
      { ...at, qrOpened: true },
      ["todo", "todo", "todo", "order"],
    ],
    [
      "codes seen on another device",
      {
        has_first_order: false,
        has_first_paid_bill: false,
        qr_previewed: true,
      },
      at,
      ["todo", "todo", "todo", "order"],
    ],
    [
      "order waiting",
      { has_first_order: true, has_first_paid_bill: false },
      { ...at, ordersAwaitingApproval: 2 },
      ["done", "todo", "todo", "approve"],
    ],
    [
      "board still loading",
      { has_first_order: true, has_first_paid_bill: false },
      { ...at, ordersAwaitingApproval: null },
      ["done", "unknown", "todo", "approve"],
    ],
    [
      "approved",
      { has_first_order: true, has_first_paid_bill: false },
      at,
      ["done", "done", "todo", "pay"],
    ],
    ["fields missing", {}, at, ["unknown", "unknown", "unknown", "print"]],
  ])("%s", (_name, flags, inputs, [order, approve, pay, next]) => {
    expect(resolveServiceProgress(status(flags), inputs)).toEqual({
      order,
      approve,
      pay,
      next,
    });
  });
});
