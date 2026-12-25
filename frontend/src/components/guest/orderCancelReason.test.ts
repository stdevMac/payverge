import en from "@/i18n/messages/en/businessDashboard.json";
import es from "@/i18n/messages/es/businessDashboard.json";
import { guestCancelReason } from "./orderCancelReason";

const presets = (messages: unknown): Record<string, string> => {
  const text = JSON.stringify(messages);
  const start = text.indexOf('"cancelReasons":{') + '"cancelReasons":'.length;
  return JSON.parse(text.slice(start, text.indexOf("}", start) + 1));
};
const t = (key: string) => `<${key}>`;

it.each([
  ["en", en],
  ["es", es],
])("translates every ready-made kitchen reason written in %s", (_, messages) => {
  const { other, ...ready } = presets(messages);
  expect(other).toBeTruthy();
  expect(Object.keys(ready)).toEqual(["soldOut", "changedMind", "mistake"]);
  expect(Object.values(ready).map((reason) => guestCancelReason(reason, t))).toEqual([
    "<orders.cancelReasonSoldOut>",
    "<orders.cancelReasonChangedMind>",
    "<orders.cancelReasonMistake>",
  ]);
});

it("leaves typed reasons alone and hides the server's own code", () => {
  expect(guestCancelReason(" No more lamb tonight ", t)).toBe("No more lamb tonight");
  expect(guestCancelReason("bill_closed", t)).toBe("");
  expect(guestCancelReason(null, t)).toBe("");
});
