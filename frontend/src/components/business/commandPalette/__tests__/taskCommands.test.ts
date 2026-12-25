import { getTranslation } from "@/i18n/getTranslation";
import { buildRecordCommands, rankCommands } from "../commandRegistry";
import { TASKS, allowedTasks } from "../taskCommands";

/** The jobs found for a query, with the real texts of a language. */
function found(query: string, locale: "en" | "es" | "es-AR", tasks = TASKS) {
  const text = (id: string, part: string) =>
    String(
      getTranslation(`businessDashboard.commandPalette.tasks.${id}.${part}`, locale),
    );
  const commands = tasks.map((task) => ({
    id: `task:${task.id}`,
    group: "tasks",
    kind: "action",
    label: text(task.id, "label"),
    description: text(task.id, "description"),
    keywords: task.keywords,
    iconKey: task.iconKey,
    locked: false,
  }));
  return rankCommands(query, commands as never).map((c) => c.id.slice(5));
}

describe("dashboard search by ordinary words", () => {
  it.each([
    ["tax", "taxes"],
    ["opening hours", "openingHours"],
    ["language", "languages"],
    ["refund", "refund"],
    ["close drawer", "closeDrawer"],
    ["invite", "invite"],
    ["password", "password"],
    ["help", "help"],
    ["delete", "deleteDish"],
    ["impuestos", "taxes"],
    ["horario", "openingHours"],
    ["idioma", "languages"],
    ["reembolso", "refund"],
    ["devolucion", "refund"],
    ["cerrar caja", "closeDrawer"],
    ["contrasena", "password"],
    ["mozo", "invite"],
    ["ayuda", "help"],
  ])("%s finds %s in every operator language", (query, id) => {
    for (const locale of ["en", "es", "es-AR"] as const) {
      expect(found(query, locale)).toContain(id);
    }
  });

  it("has a text for every job", () => {
    for (const { id } of TASKS) {
      for (const locale of ["en", "es", "es-AR"] as const) {
        const key = `businessDashboard.commandPalette.tasks.${id}.label`;
        expect(getTranslation(key, locale)).not.toBe(key);
      }
    }
  });

  it("offers staff only what they may do", () => {
    const ids = (grants: string[]) =>
      allowedTasks(true, (p) => grants.includes(p)).map((task) => task.id);
    expect(ids(["bills:refund"])).toContain("refund");
    expect(ids([])).not.toContain("refund");
    // The permission that the remove button and its route ask for.
    expect(ids(["staff:delete"])).toContain("removeStaff");
    for (const grants of [[], TASKS.flatMap((t) => t.permission ?? [])]) {
      expect(ids(grants)).not.toContain("closeRestaurant");
      expect(ids(grants)).not.toContain("password");
    }
    expect(allowedTasks(false, () => false)).toEqual(TASKS);
  });

  it("drops a job whose tab is not open to the person", () => {
    const refund = TASKS.filter((task) => task.id === "refund").map((task) => ({
      ...task,
      label: "Refund",
      description: "",
    }));
    const keys = (allowedTabs: string[]) =>
      buildRecordCommands(refund as never, {
        allowedTabs,
        isStaffUser: true,
        access: { loading: false, isSuspended: false },
      } as never).filter((command) => !command.locked);
    expect(keys(["orders"])).toEqual([]);
    expect(keys(["bills"])).toHaveLength(1);
  });
});

describe("words a restaurant uses", () => {
  it.each([
    ["logo", "logo"],
    ["agotado", "soldOut"],
    ["sold out", "soldOut"],
    ["pausar pedidos", "stopOrders"],
    ["stop orders", "stopOrders"],
    ["descuento", "discount"],
    ["discount", "discount"],
    ["cerrar sesion", "signOut"],
    ["sign out", "signOut"],
    ["mercado pago", "connectPayments"],
    ["tarjeta", "connectPayments"],
    ["sueldos", "payroll"],
    ["payroll", "payroll"],
    ["alergenos", "allergens"],
    ["allergens", "allergens"],
    ["cubierto", "taxes"],
    ["cerrado", "openingHours"],
    ["close the register", "closeDrawer"],
    ["copia de seguridad", "help"],
    ["devolver plata", "refund"],
    ["imprimir menu", "printMenu"],
    ["zona horaria", "languages"],
    ["cambiar precio", "changePrice"],
    ["exportar", "exportData"],
    ["combo", "bundles"],
  ])("%s gives %s first in every language", (query, id) => {
    for (const locale of ["en", "es", "es-AR"] as const) {
      expect(found(query, locale)[0]).toBe(id);
    }
  });
});
