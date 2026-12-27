import fs from "fs";
import path from "path";
import { logError } from "@/utils/errorLogger";
import { validatePaymentHistoryResponse } from "./payments";

jest.mock("@/utils/errorLogger", () => ({ logError: jest.fn() }));

const payment = (status: string) => ({
  id: 1,
  bill_id: 1,
  bill_number: "B-1",
  table_name: "1",
  payer_address: "",
  amount: 1,
  tip_amount: 0,
  currency: "ARS",
  tx_hash: "",
  status,
  created_at: "2026-12-26T10:00:00Z",
  updated_at: "2026-12-26T10:00:00Z",
});

it("knows every status the backend stores, so none is reported as an error", () => {
  const models = fs.readFileSync(
    path.join(process.cwd(), "../backend/internal/database/models.go"),
    "utf8",
  );
  const stored = [
    ...models.matchAll(
      /AltPaymentStatus\w+\s+AlternativePaymentStatus = "(\w+)"/g,
    ),
  ].map((match) => match[1]);
  expect(stored).toContain("rejected");
  validatePaymentHistoryResponse(stored.map(payment));
  expect(logError).not.toHaveBeenCalled();
  validatePaymentHistoryResponse([payment("lost")]);
  expect(logError).toHaveBeenCalledTimes(1);
});
