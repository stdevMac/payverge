import { readFileSync } from "fs";
import { join } from "path";
import type { Reservation } from "@/api/reservations";
import { upsertReservation } from "../upsertReservation";

const booking = (id: number, status = "pending") =>
  ({ id, status }) as unknown as Reservation;

it("keeps one entry for a booking it already has, with the newest data", () => {
  const once = upsertReservation([booking(1)], booking(2));
  expect(once.map((r) => r.id)).toEqual([1, 2]);
  const twice = upsertReservation(once, booking(2, "confirmed"));
  expect(twice).toEqual([booking(1), booking(2, "confirmed")]);
});

it("is what the dashboard does with reservation.new", () => {
  const page = readFileSync(join(__dirname, "../page.tsx"), "utf8");
  const handler = page.split('case "reservation.new": {')[1].split("break;")[0];
  expect(handler).toContain("upsertReservation(prev, reservation)");
});
