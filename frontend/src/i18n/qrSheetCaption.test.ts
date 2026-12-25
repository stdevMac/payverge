import { storefrontLocales } from "./localeRegistry";
import { qrSheetCaption } from "./qrSheetCaption";

it("has a caption in every menu language", () => {
  const captions = storefrontLocales.map((locale) => qrSheetCaption(locale));
  expect(captions.every(Boolean)).toBe(true);
  expect(new Set(captions).size).toBe(storefrontLocales.length);
});

it("leaves an unknown language to the caller", () => {
  expect(qrSheetCaption("es-ar")).toBe("Escaneá para ver el menú y pedir");
  expect(qrSheetCaption(null)).toBeNull();
  expect(qrSheetCaption("xx")).toBeNull();
});
