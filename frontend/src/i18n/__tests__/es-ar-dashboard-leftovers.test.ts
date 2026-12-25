import { getTranslation } from "../SimpleTranslationProvider";

describe("es-AR dashboard leftovers (#915)", () => {
  it("uses voseo on the service-call retry and the 86 menu hint", () => {
    const updateFailed = getTranslation(
      "businessDashboard.dashboard.tableManager.serviceCalls.updateFailed",
      "es-AR",
    ) as string;
    const dishesHint = getTranslation(
      "businessDashboard.inventoryManager.needsAttention.dishesHint",
      "es-AR",
    ) as string;

    expect(updateFailed).toMatch(/Intentá de nuevo/);
    expect(updateFailed).not.toMatch(/Inténtalo/);
    expect(dishesHint).toMatch(/abrí el Menú/);
    expect(dishesHint).not.toMatch(/\babre el Menú\b/);
  });

  it.each([
    ["dashboard.authentication.subtitle", /^Iniciá sesión/],
    ["dashboard.authentication.subtitleEmail", /^Iniciá sesión/],
    ["billCreator.messages.billMaybeSaved", /acabás de crear. Revisala/],
    ["billManager.recordPayment.empty", /Usá Registrar pago/],
    ["aiMenuOnboarding.wizard.errors.generateRetry", /Tocá Generar menú/],
    ["directorConsole.errors.deleteFailed", /Intentá nuevamente/],
    ["authModal.genericAuthError", /Intentalo de nuevo/],
    ["spacesTables.scan.mobile.doneBody", /abrí el panel/],
    ["marketingDashboard.defaults.ctaStyle.soft", /^PASÁ A VERNOS$/],
    ["marketingDashboard.defaults.ctaStyle.direct", /^PEDÍ AHORA$/],
    ["itemCustomizer.requiredMissing", /^Elegí: /],
  ])("uses voseo in %s", (key, expected) => {
    expect(getTranslation(key, "es-AR")).toMatch(expected);
  });

  it("names the wizard button exactly as the button reads", () => {
    const button = getTranslation(
      "aiMenuOnboarding.wizard.generateMenu",
      "es-AR",
    ) as string;
    for (const key of ["generationCancelled", "generateRetry", "menuTooLarge"]) {
      expect(
        getTranslation(`aiMenuOnboarding.wizard.errors.${key}`, "es-AR"),
      ).toContain(button);
    }
  });

  it.each(["en", "es", "es-AR"] as const)(
    "names the real sidebar tab in the Telegram hint (%s)",
    (locale) => {
      const tab = getTranslation(
        "businessDashboard.tabs.plugins",
        locale,
      ) as string;
      expect(
        getTranslation(
          "businessSettings.notifications.telegramNotConnected",
          locale,
        ),
      ).toContain(tab);
    },
  );
});
