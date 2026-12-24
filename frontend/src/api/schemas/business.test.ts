import { logError } from "@/utils/errorLogger";
import { validateBusiness, validateBusinessList } from "./business";

jest.mock("@/utils/errorLogger", () => ({ logError: jest.fn() }));

// What a staff session receives: the owner-only addresses are left out.
const staffBusiness = {
  id: 1,
  name: "Core Kitchen",
  logo: "",
  address: { street: "", city: "", state: "", postal_code: "", country: "" },
  tax_rate: 0,
  service_fee_rate: 0,
  tax_inclusive: false,
  service_inclusive: false,
  is_active: true,
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
};

beforeEach(() => jest.clearAllMocks());

it("accepts a business without the owner-only addresses", () => {
  expect(validateBusiness(staffBusiness)).toBe(staffBusiness);
  validateBusinessList([staffBusiness]);
  expect(logError).not.toHaveBeenCalled();
});

it("reports each problem once per session", () => {
  const broken = { ...staffBusiness, tax_rate: "8" };
  validateBusiness(broken);
  validateBusiness(broken);
  expect(logError).toHaveBeenCalledTimes(1);
  validateBusiness({ ...staffBusiness, name: null });
  expect(logError).toHaveBeenCalledTimes(2);
});
