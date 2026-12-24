import en from "@/i18n/guest-messages/en.json";
import { deliveryStatusAnnouncement } from "../deliveryStatusAnnouncement";

const lookup = (key: string): string => {
  const value = key
    .split(".")
    .reduce<unknown>((node, part) => (node as Record<string, unknown>)?.[part], en);
  if (typeof value !== "string") throw new Error(`missing guest key ${key}`);
  return value;
};

describe("deliveryStatusAnnouncement", () => {
  it.each([
    "pending",
    "confirmed",
    "preparing",
    "ready",
    "assigned",
    "picked_up",
    "in_transit",
    "nearby",
    "delivered",
    "cancelled",
    "failed",
  ])("announces %s with copy that exists", (status) => {
    expect(deliveryStatusAnnouncement(status, lookup)).not.toBe("");
  });
});
