import { ALLERGENS } from "@/constants/menu-tags";
import { storefrontLocales } from "@/i18n/localeRegistry";
import {
  ENGLISH_MARKER_LABELS,
  loadMarkerLabels,
  markerLabelLocale,
} from "./markerLabels";
import { ALLERGEN_MARKS, SEMANTIC_MARKERS } from "./planner/strategies";

describe("printed marker labels", () => {
  it("covers every allergen of the product", () => {
    expect(Object.keys(ALLERGEN_MARKS).sort()).toEqual(
      ALLERGENS.map(({ id }) => id).sort(),
    );
  });

  it.each(storefrontLocales)(
    "names every coded marker, all different, in %s",
    async (locale) => {
      const labels = await loadMarkerLabels(locale);
      const names = [
        ...Object.keys(ALLERGEN_MARKS),
        ...Object.keys(SEMANTIC_MARKERS),
      ].map((id) => labels[id]);
      expect(names.every(Boolean)).toBe(true);
      expect(new Set(names).size).toBe(names.length);
    },
  );

  it("follows the menu language and falls back to English", () => {
    expect(markerLabelLocale("es-ar")).toBe("es-AR");
    expect(markerLabelLocale("pt-BR")).toBe("pt");
    expect(markerLabelLocale("xx")).toBe("en");
    expect(ENGLISH_MARKER_LABELS.so2).toBe("Sulphur Dioxide");
  });
});
