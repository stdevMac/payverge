/**
 * Type guard functions for SSE event data validation.
 * Prevents unsafe `as unknown as T` casts from causing crashes when the
 * backend sends malformed or unexpected JSON payloads.
 */

export function isValidOrder(data: unknown): data is { id: number; status: string; business_id: number } {
  return (
    typeof data === 'object' &&
    data !== null &&
    'id' in data &&
    typeof (data as Record<string, unknown>).id === 'number' &&
    'status' in data &&
    typeof (data as Record<string, unknown>).status === 'string'
  );
}

export function isValidBill(data: unknown): data is { id: number; status: string; total_amount: number } {
  return (
    typeof data === 'object' &&
    data !== null &&
    'id' in data &&
    typeof (data as Record<string, unknown>).id === 'number' &&
    'status' in data &&
    typeof (data as Record<string, unknown>).status === 'string'
  );
}

/**
 * True when a bill event says that something changed but not what the live list
 * has to show: seating a table and most amount changes send ids only, and
 * moving or merging tables changes names and closes a bill as well.
 */
export function billEventNeedsReload(type: string, data: unknown): boolean {
  if (type === 'bill.created') return !isValidBill(data);
  if (type !== 'bill.updated') return false;
  const event = (data ?? {}) as {
    action?: unknown;
    total_amount?: unknown;
    bill?: { total_amount?: unknown } | null;
  };
  return (
    event.action === 'transfer' ||
    event.action === 'merge' ||
    typeof (event.total_amount ?? event.bill?.total_amount) !== 'number'
  );
}

export function isValidReservation(data: unknown): data is { id: number; customer_name: string } {
  return (
    typeof data === 'object' &&
    data !== null &&
    'id' in data &&
    typeof (data as Record<string, unknown>).id === 'number'
  );
}
