import { deliveryChangedAt } from "../dispatchBoardLoad";
import type { DeliveryOrder } from "@/api/delivery";

const order = (fields: Partial<DeliveryOrder>) =>
  ({
    created_at: "2026-07-05T20:00:00Z",
    updated_at: "2026-07-06T09:00:00Z",
    ...fields,
  }) as DeliveryOrder;

it("dates a finished order by when it finished, not by its last change", () => {
  const at = "2026-07-05T23:40:00Z";
  expect(deliveryChangedAt(order({ actual_delivery_time: at }))).toBe(at);
  expect(deliveryChangedAt(order({ cancelled_at: at }))).toBe(at);
  expect(
    deliveryChangedAt(order({ cancelled_at: null, actual_delivery_time: undefined })),
  ).toBe("2026-07-06T09:00:00Z");
});
