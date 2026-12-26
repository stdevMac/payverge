import { ExtractedMenu, MenuCategory } from "@/api/business";
import { asDollars } from "@/types/money";
import { tryParseLocaleDecimal } from "@/lib/parseLocaleDecimal";
import { usesThreeDecimals } from "@/lib/currencyUnits";

// ".75" and "$.75" are 0.75, but the dot in "Rs.75" and "S/.75" ends the sign.
const PRINTED_NUMBER =
  /(?:(?:^|[^\p{L}\p{N}/.,])[.,](?=\d))?\d[\d.,' \u00a0\u202f\u2019]*/gu;
const PER_WEIGHT =
  /(?:\/|\b(?:per|por|al|the|el)\s)\s*(?:kg|kilo|lbs?|libra|pound|oz|onza|ounce|gr?|litro|liter|litre|l)(?!\p{L})/iu;

/**
 * Reads a price as printed on a menu: "$12.000", "R$ 45", "120 kr", "12,-".
 * A menu that prints "1,200" or "12.000" means thousands, except in currencies
 * that are written with three decimals. Returns null when the text has digits
 * but no single price in it, so the operator can type the price.
 */
export function parseExtractedPrice(
  text: string,
  currency: string,
): number | null {
  const numbers = String(text ?? "").match(PRINTED_NUMBER);
  if (!numbers) return 0;
  // "75¢" is not 75, and "¢75" may mean colones. "35 €/kg" is not the price of
  // one plate.
  if (numbers.length > 1 || text.includes("¢") || PER_WEIGHT.test(text)) {
    return null;
  }
  const amount = numbers[0].replace(/^[^\d.,]+|\D+$/g, "");
  // ".500" is only half a dinar where prices have three decimals.
  if (/^[.,]\d{3}/.test(amount) && !usesThreeDecimals(currency)) return null;
  const parsed = tryParseLocaleDecimal(amount, { currency });
  if (parsed !== null) return parsed;
  return /^[1-9]\d{0,2}[.,]\d{3}$/.test(amount) && !usesThreeDecimals(currency)
    ? Number(amount.replace(/\D/, ""))
    : null;
}

// "-3", "-$3", "$-3" and "Half portion -$3" are discounts. In "Bacon - $3" the
// spaced dash only separates the name from the price.
const DISCOUNT_SIGN = /^\s*[-\u2212]\D*\d|(?:\s|\p{Sc})[-\u2212][^\s\d]*\d/u;

/** Like parseExtractedPrice, but an add-on can also lower the price. */
export function parseExtractedPriceChange(
  text: string,
  currency: string,
): number | null {
  const amount = parseExtractedPrice(text, currency);
  return amount && DISCOUNT_SIGN.test(text) ? -amount : amount;
}

// Words on a menu that cover two allergens. The server imports both, so the
// review shows both.
const WIDE_ALLERGENS: Record<string, string[]> = {
  shellfish: ["crustaceans", "mollusc"],
  nuts: ["treenuts", "peanut"],
};

function allWideAllergens(allergens: string[]): string[] {
  return [
    ...new Set(
      allergens.flatMap((name) => {
        const word = name.trim().toLowerCase();
        return Object.hasOwn(WIDE_ALLERGENS, word) ? WIDE_ALLERGENS[word] : [name];
      }),
    ),
  ];
}

// mapExtractedMenu turns OCR/AI-extracted string prices into Dollars. Items are
// stamped with the venue currency: the extracted one is a symbol ("$", "€").
export function mapExtractedMenu(
  extractedMenu: ExtractedMenu,
  currency: string,
): MenuCategory[] {
  return extractedMenu.categories.map((cat) => ({
    name: cat.name,
    description: "",
    items: cat.items.map((item) => ({
      id: `temp-${Math.random().toString(36).slice(2)}`,
      name: item.name,
      description: item.description,
      price: asDollars(parseExtractedPrice(item.price, currency) ?? 0),
      currency,
      image: item.image_url || "",
      images: item.image_url ? [item.image_url] : [],
      allergens: allWideAllergens(item.allergens || []),
      dietary_tags: item.dietary_tags || [],
      is_available: true,
      options:
        item.add_ons?.map((addon) => ({
          id: `addon-${Math.random().toString(36).slice(2)}`,
          name: addon.name,
          price_change: asDollars(
            parseExtractedPriceChange(addon.price, currency) ?? 0,
          ),
          is_required: false,
        })) || [],
    })),
  }));
}

/** The printed text of each price that could not be read, by dish or add-on id. */
export function unreadPriceTexts(
  extractedMenu: ExtractedMenu,
  categories: MenuCategory[],
  currency: string,
): Record<string, string> {
  const texts: Record<string, string> = {};
  extractedMenu.categories.forEach((cat, c) =>
    cat.items.forEach((item, i) => {
      const id = categories[c].items[i].id;
      if (id && parseExtractedPrice(item.price, currency) === null) {
        texts[id] = item.price;
      }
      item.add_ons?.forEach((addon, a) => {
        const addonId = categories[c].items[i].options?.[a]?.id;
        if (addonId && parseExtractedPriceChange(addon.price, currency) === null) {
          texts[addonId] = addon.price;
        }
      });
    }),
  );
  return texts;
}
