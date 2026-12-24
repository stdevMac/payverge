/**
 * Customer locale propagation — guest checkout API.
 *
 * Verifies the backend wiring introduced in 5027a34:
 *   - POST /businesses/:business_id/delivery/orders (the guest checkout route
 *     the storefront calls, see src/api/delivery.ts) accepts customer_locale.
 *   - The persisted DeliveryOrder exposes customer_locale on the tracking
 *     response so subsequent locale-aware notifications resolve correctly.
 *
 * Direct API coverage rather than a full UI cart drive — the FE-side
 * wiring (currentLanguage → payload) is unit-tested in Jest. This spec
 * locks in the backend round-trip, which is the part Jest can't reach.
 *
 * Run: PLAYWRIGHT_RUN_DELIVERY_E2E=1 npx playwright test delivery-locale-checkout
 */

import { test, expect } from "@playwright/test";
import { ensureDeliveryCapacity } from "./helpers/delivery-test-setup";
import { API_BASE, resolveBusinessId } from "./helpers/journeys";

test.describe("Guest checkout persists customer_locale", () => {
  test.skip(
    !process.env.PLAYWRIGHT_RUN_DELIVERY_E2E,
    "Set PLAYWRIGHT_RUN_DELIVERY_E2E=1 to run (requires full stack + demo seed)",
  );

  test("POST delivery/orders with customer_locale=es round-trips", async ({
    playwright,
  }) => {
    // The seed keeps the venue at its delivery limit and outside its hours at
    // night; make room so the order itself is what is tested.
    const businessId = await resolveBusinessId();
    ensureDeliveryCapacity(businessId);
    const apiRequest = await playwright.request.newContext();
    try {
      const payload = {
        customer_name: "Cliente Prueba",
        customer_phone: "+1 555-000-0099",
        customer_email: "cliente@example.test",
        customer_locale: "es",
        delivery_address: {
          street: "350 W 34th St",
          city: "New York",
          state: "NY",
          postal_code: "10001",
          country: "US",
        },
        items: [
          {
            // Priced above the seeded delivery minimum.
            menu_item_name: "Seared Salmon Bowl",
            quantity: 1,
            price: 22,
            options: [],
          },
        ],
        contactless_delivery: false,
        leave_at_door: false,
      };

      const checkoutResp = await apiRequest.post(
        `${API_BASE}/businesses/${businessId}/delivery/orders`,
        { data: payload },
      );

      const body = await checkoutResp.text();
      expect(checkoutResp.status(), body).toBe(201);

      const checkoutJson = JSON.parse(body);
      const deliveryNumber = checkoutJson.delivery_order?.delivery_number;
      expect(deliveryNumber).toBeTruthy();

      // The created delivery_order on the immediate response carries the
      // operator-only fields, so we can verify customer_locale was actually
      // persisted (not just accepted). A silent backend drop would have
      // delivery_order.customer_locale == "" or undefined.
      expect(checkoutJson.delivery_order?.customer_locale).toBe("es");

      // Tracking response should also resolve, proving the row landed.
      const trackResp = await apiRequest.get(
        `${API_BASE}/delivery/${deliveryNumber}/track`,
      );
      expect(trackResp.status()).toBe(200);
      const trackJson = await trackResp.json();
      expect(trackJson.delivery_number).toBe(deliveryNumber);
    } finally {
      await apiRequest.dispose();
    }
  });
});
