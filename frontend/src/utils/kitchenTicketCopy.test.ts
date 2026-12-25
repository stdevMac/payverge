import fs from "fs";
import path from "path";
import { getTranslation } from "@/i18n/getTranslation";
import {
  kitchenAllergenLabel,
  kitchenItemsToPrepareLabel,
  kitchenNoteLabels,
  localizeItemNote,
  localizeKitchenOrderNote,
  visibleKitchenOrderNote,
} from "./kitchenTicketCopy";

const LOCALES = ["en", "es", "es-AR"] as const;

describe("kitchenAllergenLabel (#776)", () => {
  it("matches menu-builder operator labels for Harvest Bowl leftovers", () => {
    expect(kitchenAllergenLabel("gluten", "en")).toBe("Gluten");
    expect(kitchenAllergenLabel("sesame", "en")).toBe("Sesame");
    expect(kitchenAllergenLabel("gluten", "es")).toBe("Gluten");
    expect(kitchenAllergenLabel("sesame", "es")).toBe("Sésamo");
    expect(kitchenAllergenLabel("gluten", "es-AR")).toBe("Gluten");
    expect(kitchenAllergenLabel("sesame", "es-AR")).toBe("Sésamo");
  });

  it("never renders the raw token or CSS-style GLUTEN/SESAME", () => {
    for (const locale of LOCALES) {
      expect(kitchenAllergenLabel("gluten", locale)).not.toBe("gluten");
      expect(kitchenAllergenLabel("sesame", locale)).not.toBe("sesame");
      expect(kitchenAllergenLabel("gluten", locale)).not.toBe("GLUTEN");
      expect(kitchenAllergenLabel("sesame", locale)).not.toBe("SESAME");
    }
  });
});

describe("localizeKitchenOrderNote (#776)", () => {
  it("rewrites leftover English suffixes and the seed table/counter prefix", () => {
    expect(
      localizeKitchenOrderNote("Table 1 - Additional Items", kitchenNoteLabels("es")),
    ).toBe("Mesa 1 - Artículos adicionales");
    expect(
      localizeKitchenOrderNote("Table 1 - Initial Order", kitchenNoteLabels("es")),
    ).toBe("Mesa 1 - Pedido inicial");
    expect(
      localizeKitchenOrderNote("Counter 2 - Initial Order", kitchenNoteLabels("es")),
    ).toBe("Mostrador 2 - Pedido inicial");
    expect(
      localizeKitchenOrderNote("Table 1 - Additional Items", kitchenNoteLabels("en")),
    ).toBe("Table 1 - Additional Items");
    expect(
      localizeKitchenOrderNote("Table 1 - Additional Items", kitchenNoteLabels("es-AR")),
    ).toBe("Mesa 1 - Artículos adicionales");
  });

  it("keeps custom table names in chrome notes untouched", () => {
    // Only English `<Table|Counter> <digits>` seeds are remapped — a renamed
    // table keeps its stored identity on every operator locale.
    expect(
      localizeKitchenOrderNote("Patio A - Additional Items", kitchenNoteLabels("es")),
    ).toBe("Patio A - Artículos adicionales");
    expect(
      localizeKitchenOrderNote(
        "Tablecloth Corner - Initial Order",
        kitchenNoteLabels("es"),
      ),
    ).toBe("Tablecloth Corner - Pedido inicial");
  });

  it("keeps freeform cook notes and Chopper notes untouched", () => {
    expect(
      localizeKitchenOrderNote("No onions — extra spicy", kitchenNoteLabels("es")),
    ).toBe("No onions — extra spicy");
    expect(
      localizeKitchenOrderNote("Chopper notes", kitchenNoteLabels("es")),
    ).toBe("Chopper notes");
    expect(
      localizeKitchenOrderNote("Chopper notes", kitchenNoteLabels("en")),
    ).toBe("Chopper notes");
  });

  it("resolves kitchenDisplay note keys in every operator locale", () => {
    for (const locale of LOCALES) {
      const additional = getTranslation(
        "kitchenDisplay.notes.additionalItems",
        locale,
      );
      const initial = getTranslation("kitchenDisplay.notes.initialOrder", locale);
      expect(typeof additional).toBe("string");
      expect(typeof initial).toBe("string");
      expect(additional).not.toMatch(/^kitchenDisplay\./);
      expect(initial).not.toMatch(/^kitchenDisplay\./);
    }
    expect(getTranslation("kitchenDisplay.notes.additionalItems", "es")).toBe(
      "Artículos adicionales",
    );
    expect(getTranslation("kitchenDisplay.notes.additionalItems", "es")).not.toBe(
      getTranslation("kitchenDisplay.notes.additionalItems", "en"),
    );
  });
});

describe("kitchen ticket item count pluralization (#827)", () => {
  it("uses a singular form for one item to prepare", () => {
    expect(kitchenItemsToPrepareLabel(1, "en")).toBe("1 item to prepare");
    expect(kitchenItemsToPrepareLabel(2, "en")).toBe("2 items to prepare");
    expect(kitchenItemsToPrepareLabel(1, "es")).toBe("1 artículo para preparar");
    expect(kitchenItemsToPrepareLabel(3, "es")).toBe(
      "3 artículos para preparar",
    );
    expect(kitchenItemsToPrepareLabel(1, "es-AR")).toBe(
      "1 artículo para preparar",
    );
  });

  it("Kitchen cards pick the plural form at the use sites", () => {
    const kitchen = fs.readFileSync(
      path.join(process.cwd(), "src/components/business/Kitchen.tsx"),
      "utf8",
    );
    expect(kitchen).toMatch(/kitchenItemsToPrepareLabel\(/);
    expect(kitchen).toMatch(/countKey\(\s*"needsApproval\.items"/);
  });
});

describe("kitchen surfaces wire the shared helpers (#776)", () => {
  it("Kitchen list and KDS both localize chips and leftover note chrome", () => {
    const kitchen = fs.readFileSync(
      path.join(process.cwd(), "src/components/business/Kitchen.tsx"),
      "utf8",
    );
    const kds = fs.readFileSync(
      path.join(
        process.cwd(),
        "src/components/business/KitchenDisplayMode.tsx",
      ),
      "utf8",
    );
    expect(kitchen).toMatch(/KitchenAllergenChips/);
    // Localizes through localizeKitchenOrderNote; its own cases are below.
    expect(kitchen).toMatch(/visibleKitchenOrderNote/);
    expect(kds).toMatch(/KitchenAllergenChips/);
    expect(kds).toMatch(/visibleKitchenOrderNote/);
    expect(kitchen).not.toMatch(/uppercase tracking-wide/);
    expect(kds).not.toMatch(/uppercase tracking-wide/);
  });
});

describe("visibleKitchenOrderNote", () => {
  const en = kitchenNoteLabels("en");
  const es = kitchenNoteLabels("es");

  it.each([
    ["Table 1 - Initial Order", "Table 1"],
    ["Mesa 1 - Initial Order", "Table 1"],
    ["Mesa 1 - Pedido inicial", "Mesa 1"],
    ["Tisch Patio A - Initial Order", "Patio A"],
    ["Patio A - Initial Order", "Patio A"],
  ])("hides the automatic note %s under the headline %s", (note, table) => {
    expect(visibleKitchenOrderNote(note, es, table)).toBe("");
  });

  it.each([
    ["No onions, please", "Table 1"],
    ["Peanut allergy 1 - Initial Order", "Table 1"],
    ["Allergy 1 - Initial Order", "Table 1"],
    ["Table 1 - Initial Order\nNo onions", "Table 1"],
    ["No onions. Table 1 - Initial Order", "Table 1"],
    ["Table 1 - Initial Order, no onions", "Table 1"],
  ])("keeps what someone typed: %s", (note, table) => {
    expect(visibleKitchenOrderNote(note, en, table)).toContain(
      note.split(" - ")[0],
    );
  });

  it("keeps a note that names another table, or when no table is shown", () => {
    expect(visibleKitchenOrderNote("Table 2 - Initial Order", es, "Table 1")).toBe(
      "Mesa 2 - Pedido inicial",
    );
    expect(visibleKitchenOrderNote("Table 1 - Initial Order", es, null)).toBe(
      "Mesa 1 - Pedido inicial",
    );
  });

  it("keeps the note of a later order, which says these are extra items", () => {
    expect(
      visibleKitchenOrderNote("Table 1 - Additional Items", en, "Table 1"),
    ).toBe("Table 1 - Additional Items");
  });

  it("knows the word guest checkout writes in every guest language", () => {
    const dir = path.join(process.cwd(), "src/i18n/guest-messages");
    for (const file of fs.readdirSync(dir).filter((f) => f.endsWith(".json"))) {
      const messages = JSON.parse(fs.readFileSync(path.join(dir, file), "utf8"));
      const word = messages.menu?.tableLabel;
      if (!word) continue;
      expect([
        file,
        visibleKitchenOrderNote(`${word} 4 - Initial Order`, en, "Table 4"),
      ]).toEqual([file, ""]);
    }
  });

  it("is empty without a note", () => {
    expect(visibleKitchenOrderNote("  ", en, "Table 1")).toBe("");
    expect(visibleKitchenOrderNote(undefined, en)).toBe("");
  });
});

describe("localizeItemNote", () => {
  it("translates what checkout wrote and leaves a guest's words alone", () => {
    expect(localizeItemNote("Not chosen: Steak - Doneness", "es")).toBe(
      "Sin elegir: Steak - Doneness",
    );
    expect(localizeItemNote("no onion", "es")).toBe("no onion");
    expect(localizeItemNote(undefined, "es")).toBe("");
  });
});
