import type {
  DeliveryZoneDto,
  UpdateDeliverySettingsInput,
  UpdateDeliveryZoneInput,
} from "@/api/delivery";

const isStored = (zone: { id?: number }) => zone.id != null && zone.id > 0;

/** Without the client-only key, and without the placeholder id of a new zone. */
export function zoneForServer({
  id,
  _client_key: _clientKey,
  ...zone
}: DeliveryZoneDto): UpdateDeliveryZoneInput {
  return id != null && id > 0 ? { id, ...zone } : zone;
}

/** New and edited zones, zones of a failed save, and the ids of deleted ones. */
export function zoneChanges(
  zones: DeliveryZoneDto[],
  saved: DeliveryZoneDto[],
  failed: UpdateDeliveryZoneInput[] = [],
): Pick<UpdateDeliverySettingsInput, "zones" | "removed_zone_ids"> {
  const wire = (zone?: DeliveryZoneDto) => zone && JSON.stringify(zoneForServer(zone));
  const savedById = new Map(saved.map((zone) => [zone.id, zone]));
  const changed = zones.filter(
    (zone) =>
      !isStored(zone) ||
      failed.some((sent) => sent.id === zone.id) ||
      wire(zone) !== wire(savedById.get(zone.id)),
  );
  const kept = new Set(zones.map((zone) => zone.id));
  return {
    zones: changed.map(zoneForServer),
    removed_zone_ids: saved.map((zone) => zone.id).filter((id) => !kept.has(id)),
  };
}

/**
 * Zones after a save during which they were edited again. A new zone has its
 * real id now, and sending it without one would create it a second time. Zones
 * made in another window are added, or the next save would delete them; those
 * deleted there go, unless they were edited here.
 */
export function mergeZonesEditedWhileSaving(
  sent: DeliveryZoneDto[],
  current: DeliveryZoneDto[],
  saved: DeliveryZoneDto[],
): DeliveryZoneDto[] {
  const savedIds = new Map(saved.map((zone) => [zone._client_key, zone.id]));
  const sentKeys = new Set(sent.map((zone) => zone._client_key));
  return [
    ...current
      .filter((zone) => savedIds.has(zone._client_key) || !sent.includes(zone))
      .map((zone) =>
        isStored(zone)
          ? zone
          : { ...zone, id: savedIds.get(zone._client_key) ?? zone.id },
      ),
    ...saved.filter((zone) => !sentKeys.has(zone._client_key)),
  ];
}

/**
 * Finds the new zones of failed saves that did reach the server: stored zones
 * this window does not know, with the name and priority it sent. They get
 * their id here and count as saved, so they are neither created again nor left
 * behind when deleted here since.
 */
export function adoptCreatedZones(
  zones: DeliveryZoneDto[],
  saved: DeliveryZoneDto[],
  failed: UpdateDeliveryZoneInput[],
  stored: DeliveryZoneDto[],
): { zones: DeliveryZoneDto[]; saved: DeliveryZoneDto[] } {
  const same = (a: UpdateDeliveryZoneInput, b: UpdateDeliveryZoneInput) =>
    a.name?.trim() === b.name?.trim() && a.priority === b.priority;
  const known = new Set([...saved, ...zones].map((zone) => zone.id));
  const arrived = stored.filter(
    (zone) =>
      !known.has(zone.id) && failed.some((sent) => !sent.id && same(sent, zone)),
  );
  const left = [...arrived];
  return {
    zones: zones.map((zone) => {
      const i = isStored(zone) ? -1 : left.findIndex((other) => same(zone, other));
      return i < 0 ? zone : { ...zone, id: left.splice(i, 1)[0].id };
    }),
    saved: [...saved, ...arrived],
  };
}

/** Failed saves add up: any of them may have arrived. */
export function addFailedSave(
  failed: UpdateDeliverySettingsInput,
  payload: UpdateDeliverySettingsInput,
): UpdateDeliverySettingsInput {
  const all: UpdateDeliverySettingsInput = { ...failed, ...payload };
  if (failed.zones && payload.zones) {
    all.zones = [...failed.zones, ...payload.zones];
  }
  if (failed.external_partner_links && payload.external_partner_links) {
    all.external_partner_links = [
      ...failed.external_partner_links,
      ...payload.external_partner_links,
    ];
  }
  return all;
}
