import { z } from 'zod';
import { logError } from '@/utils/errorLogger';

const BusinessAddressSchema = z.object({
  street: z.string(),
  city: z.string(),
  state: z.string(),
  postal_code: z.string(),
  country: z.string(),
}).loose();

const BusinessSchema = z.object({
  id: z.number(),
  business_id: z.string().optional(),
  // Owner-only fields: the backend leaves them out for staff.
  owner_address: z.string().optional(),
  owner_name: z.string().optional(),
  name: z.string(),
  logo: z.string(),
  address: BusinessAddressSchema,
  settlement_address: z.string().optional(),
  tipping_address: z.string().optional(),
  tax_rate: z.number(),
  service_fee_rate: z.number(),
  tax_inclusive: z.boolean(),
  service_inclusive: z.boolean(),
  is_active: z.boolean(),
  closed_at: z.string().nullish(),
  created_at: z.string(),
  updated_at: z.string(),
}).loose();

// The same response shape is fetched on every dashboard load, so each distinct
// problem is reported once per session instead of draining the error-log limit.
const reportedProblems = new Set<string>();

function reportOnce(message: string, functionName: string): void {
  if (reportedProblems.has(message)) return;
  reportedProblems.add(message);
  void logError(message, 'ApiValidation', functionName);
}

export function validateBusiness<T>(data: T): T {
  const result = BusinessSchema.safeParse(data);
  if (!result.success) {
    reportOnce(
      `Business response validation failed: ${result.error.message}`,
      'validateBusiness'
    );
  }
  return data;
}

export function validateBusinessList<T>(data: T): T {
  const result = z.array(BusinessSchema).safeParse(data);
  if (!result.success) {
    reportOnce(
      `Business list response validation failed: ${result.error.message}`,
      'validateBusinessList'
    );
  }
  return data;
}
