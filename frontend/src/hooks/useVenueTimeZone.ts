import { useQuery } from "@tanstack/react-query";
import { scheduleSettingsApi } from "@/api/scheduleSettings";

/**
 * The venue's timezone for staff, who cannot read the venue itself. Undefined
 * until it is known: Intl then formats in the device's zone.
 */
export function useVenueTimeZone(businessId: string): string | undefined {
  const { data } = useQuery({
    queryKey: ["schedule", businessId, "settings"],
    queryFn: () => scheduleSettingsApi.get(businessId),
    staleTime: 5 * 60 * 1000,
    retry: false,
  });
  return data?.timezone || undefined;
}
