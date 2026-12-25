import { axiosInstance } from './tools/instance';

// Counter interfaces
export interface Counter {
  id: number;
  business_id: number;
  counter_number: number;
  name: string;
  is_active: boolean;
  current_bill_id?: number;
  created_at: string;
  updated_at: string;
}

interface CounterSettings {
  counter_enabled: boolean;
  counter_count: number;
  counter_prefix: string;
}

/** Shared with BE `binding:"required,max=5"` (L2-32). */
export const COUNTER_PREFIX_MAX_LENGTH = 5;

export interface UpdateCounterSettingsRequest {
  counter_enabled: boolean;
  counter_count: number;
  counter_prefix: string;
}

export interface CountersResponse {
  counters: Counter[];
  business: CounterSettings;
}

// Counter API functions

// Update counter settings for a business
export const updateCounterSettings = async (
  businessId: number,
  settings: UpdateCounterSettingsRequest
): Promise<{ message: string }> => {
  const response = await axiosInstance.put(
    `/inside/businesses/${businessId}/counters/settings`,
    settings
  );
  return response.data;
};

// Get all counters for a business
export const getBusinessCounters = async (
  businessId: number
): Promise<CountersResponse> => {
  const response = await axiosInstance.get(
    `/inside/businesses/${businessId}/counters`
  );
  return response.data;
};

/** An active counter with the open bill on it. */
export type BusyCounter = Pick<
  Counter,
  "id" | "business_id" | "counter_number" | "name" | "is_active"
> & { active_bill_id: number };

// The counters for a new bill: the free ones, and those with an open bill.
export const getAvailableCounters = async (
  businessId: number
): Promise<{ counters: Counter[]; busy_counters?: BusyCounter[] }> => {
  const response = await axiosInstance.get(
    `/inside/businesses/${businessId}/counters/available`
  );
  return response.data;
};
