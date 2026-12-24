import type { ExtractedMenu } from "@/api/business";

/**
 * Turns a pasted or typed list into menu categories.
 *
 * One dish per line with its price at the end. A line without a price is a
 * category when dishes follow it, and otherwise a dish that still needs a
 * price. Columns separated by tabs, semicolons or commas work too, with or
 * without a header row.
 *
 * Prices keep the text that was typed. The review editor reads them, so a
 * pasted list and a scanned menu follow the same money rules.
 */
export interface ParsedDish {
  name: string;
  /** As typed; empty when the line had no price. */
  price: string;
  description: string;
}

export interface ParsedCategory {
  name: string;
  items: ParsedDish[];
}

const CURRENCY =
  "(?:[A-Za-z]{0,3}\\p{Sc}|S\\/\\.?|[A-Z]{3}|kr\\.?|z\u0142|K\u010d|Ft|lei|euros?|Gs\\.?|Bs\\.?|Rs\\.?|\uc6d0|\u5186|\u5143|pesos?|d[o\u00f3]lares|dollars?)";
const NUMBER =
  "(?:\\d{1,3}(?:[.,'\u2019\u00a0\u202f]\\d{3})+(?:[.,]\\d{1,2})?|\\d+(?:[.,]\\d{1,3})?)";
// A space only groups thousands next to a currency sign: "Combo 2 500" may be
// the dish "Combo 2" for 500.
const SPACED_NUMBER = "\\d{1,3}(?: \\d{3})+(?:[.,]\\d{1,2})?";
const PRICE = `(?:${CURRENCY}\\s?(?:${SPACED_NUMBER}|${NUMBER})|(?:${SPACED_NUMBER})\\s?\\p{Sc}|${NUMBER}(?:\\s?${CURRENCY}(?![\\p{L}\\d]))?)(?:[.,]?-)?`;

// "8 / 12" is two prices. It is kept whole, so that the review asks which one.
const PRICES = `${PRICE}(?:\\s*[\\/|]\\s*${PRICE})*`;
const ONLY_PRICE = new RegExp(`^${PRICES}$`, "u");
const TRAILING_PRICE = new RegExp(
  `(?:^|[\\s.\u2026\u00b7_\\-\u2013\u2014:=|,;]|(?=\\p{Sc}))(${PRICES})$`,
  "u",
);
const LEADING_PRICE = new RegExp(
  `^((?:[A-Za-z]{0,3}\\p{Sc})\\s?(?:${SPACED_NUMBER}|${NUMBER}))\\s+(?=\\p{L})`,
  "u",
);
const LEADERS = /[\s.\u2026\u00b7_\-\u2013\u2014:=|,;]+$/u;
const BULLET = /^(?:[\u2022\u25cf\u25aa\u25e6\u2023*\u00b7]|[-\u2013\u2014](?=\s)|\d{1,3}[.)](?=\s))\s*/u;
const HEADER_NAMES: Record<"name" | "price" | "category" | "description", RegExp> = {
  name: /^(name|item|dish|product|nombre|plato|producto|art[ií]culo)s?$/i,
  price: /^(price|cost|precio|importe|valor)s?$/i,
  category: /^(category|section|categor[ií]a|secci[oó]n|rubro)$/i,
  description: /^(description|details|descripci[oó]n|detalle)s?$/i,
};

function splitColumns(line: string, delimiter: string): string[] {
  const cells: string[] = [];
  let cell = "";
  let quoted = false;
  for (let i = 0; i < line.length; i += 1) {
    const char = line[i];
    if (quoted) {
      if (char !== '"') cell += char;
      else if (line[i + 1] === '"') {
        cell += '"';
        i += 1;
      } else quoted = false;
    } else if (char === '"' && cell.trim() === "") {
      cell = "";
      quoted = true;
    } else if (char === delimiter) {
      cells.push(cell.trim());
      cell = "";
    } else cell += char;
  }
  cells.push(cell.trim());
  return cells;
}

type Columns = Partial<Record<keyof typeof HEADER_NAMES, number>>;

function readHeader(line: string): { delimiter: string; columns: Columns } | null {
  const delimiter = ["\t", ";", ","].find((d) => line.includes(d));
  if (!delimiter) return null;
  const cells = splitColumns(line, delimiter);
  const columns: Columns = {};
  for (const key of Object.keys(HEADER_NAMES) as (keyof Columns)[]) {
    const at = cells.findIndex((cell) => HEADER_NAMES[key].test(cell));
    if (at >= 0) columns[key] = at;
  }
  return columns.name !== undefined && columns.price !== undefined
    ? { delimiter, columns }
    : null;
}

/** Puts "8,50" back together when a comma file did not quote its prices. */
function rejoinDecimals(cells: string[], expected: number): string[] {
  const joined = [...cells];
  for (let i = 0; i < joined.length - 1 && joined.length > expected; i += 1) {
    if (/\d$/.test(joined[i]) && ONLY_PRICE.test(joined[i]) && /^\d{2}$/.test(joined[i + 1])) {
      joined.splice(i, 2, `${joined[i]},${joined[i + 1]}`);
    }
  }
  return joined;
}

function splitTrailingPrice(text: string): { name: string; price: string } | null {
  const match = TRAILING_PRICE.exec(text);
  if (match) {
    const name = text.slice(0, match.index).replace(LEADERS, "").trim();
    // "Empanadas x 12" counts pieces and "Pizza 1/2" is a size.
    const isCount =
      (/(?:^|\s)[x\u00d7]$/i.test(name) && /^\d+$/.test(match[1])) ||
      /^[13]\/[234]$/.test(match[1]);
    if (name && !isCount) return { name, price: match[1].trim() };
  }
  const leading = LEADING_PRICE.exec(text);
  return leading
    ? { name: text.slice(leading[0].length).trim(), price: leading[1].trim() }
    : null;
}

function dishFromCells(cells: string[]): ParsedDish | null {
  const filled = cells.filter(Boolean);
  if (filled.length < 2) return null;
  const priceAt = filled.findIndex((cell, i) => i > 0 && ONLY_PRICE.test(cell));
  if (priceAt < 0) return null;
  const rest = filled.filter((_, i) => i !== priceAt);
  return {
    name: rest[0],
    price: filled[priceAt],
    description: rest.slice(1).join(", "),
  };
}

function readDish(line: string): ParsedDish | null {
  if (line.includes("\t")) {
    const dish = dishFromCells(splitColumns(line, "\t"));
    if (dish) return dish;
  }
  if (line.includes(";")) {
    const dish = dishFromCells(splitColumns(line, ";"));
    if (dish) return dish;
  }
  const text = line.replace(/\t+/g, " ").trim();
  // "Soup,with bread,8.50" is a file; "Flan, with cream 3500" is a sentence.
  if (/^"|,(?=[^\s\d])|,\s*\p{Sc}?\d[^,]*,/u.test(text)) {
    const dish = dishFromCells(splitColumns(text, ","));
    if (dish && !/^\d+[.,]?\d*$/.test(dish.description)) return dish;
  }
  const split = splitTrailingPrice(text);
  return split && { ...split, description: "" };
}

const hasLowercase = (text: string) => text !== text.toUpperCase();
const isShouted = (text: string) =>
  /\p{L}{3}/u.test(text) && text === text.toUpperCase();

export function parseMenuList(
  text: string,
  fallbackCategory: string,
): ParsedCategory[] {
  const categories: ParsedCategory[] = [];
  const categoryNamed = (name: string): ParsedCategory => {
    const same = categories.find(
      (category) => category.name.toLowerCase() === name.toLowerCase(),
    );
    if (same) return same;
    const created = { name, items: [] };
    categories.push(created);
    return created;
  };

  const lines = text
    .split(/\r\n?|\n/)
    .map((line) => line.replace(/\ufeff/g, "").replace(/^ +| +$/g, ""))
    .filter((line) => line.trim());
  if (lines.length === 0) return [];

  const header = readHeader(lines[0]);
  if (header) {
    const { delimiter, columns } = header;
    const width = splitColumns(lines[0], delimiter).length;
    for (const line of lines.slice(1)) {
      const raw = splitColumns(line, delimiter);
      const cells = delimiter === "," ? rejoinDecimals(raw, width) : raw;
      const at = (key: keyof Columns) => cells[columns[key] ?? -1] ?? "";
      if (!at("name")) continue;
      categoryNamed(at("category") || fallbackCategory).items.push({
        name: at("name"),
        price: at("price"),
        description: at("description"),
      });
    }
    return categories;
  }

  const rows = joinLonePrices(lines.map((line) => {
    const marked = /^\s*#+\s*/.test(line);
    const body = line.replace(/^\s*#+\s*/, "").trim().replace(BULLET, "");
    const dish = marked ? null : readDish(body);
    return { body, dish, marked: marked || (!dish && /:$/.test(body)) };
  }));
  const mixedCase = rows.some(({ dish }) => dish && hasLowercase(dish.name));

  let current: ParsedCategory | null = null;
  let afterHeading = false;
  rows.forEach(({ body, dish, marked }, i) => {
    if (dish) {
      current ??= categoryNamed(fallbackCategory);
      current.items.push(dish);
      afterHeading = false;
      return;
    }
    const name = body.replace(/[\s:]+$/, "").trim();
    if (!name) return;
    const next = rows[i + 1];
    const strong = marked || (mixedCase && isShouted(name));
    if (next && (strong || (next.dish && !afterHeading))) {
      current = categoryNamed(name);
      afterHeading = strong;
      return;
    }
    const last = current?.items[current.items.length - 1];
    if (last && /^[(\p{Ll}]/u.test(name) && /^\p{Lu}/u.test(last.name)) {
      last.description = [last.description, name].filter(Boolean).join(" ");
      return;
    }
    current ??= categoryNamed(fallbackCategory);
    current.items.push({ name, price: "", description: "" });
    afterHeading = false;
  });
  return categories;
}

interface Row {
  body: string;
  dish: ParsedDish | null;
  marked: boolean;
}

/**
 * Text copied from a PDF or a web page often has the price on its own line,
 * under the dish or under its description. Gives it back to that dish.
 */
function joinLonePrices(rows: Row[]): Row[] {
  const joined: Row[] = [];
  for (const row of rows) {
    const last = joined[joined.length - 1];
    if (!ONLY_PRICE.test(row.body) || !last || last.dish || last.marked) {
      joined.push(row);
      continue;
    }
    const above = joined[joined.length - 2];
    if (above && !above.dish && !above.marked && /^[(\p{Ll}]|,\s/u.test(last.body)) {
      joined.pop();
      above.dish = { name: above.body, price: row.body, description: last.body };
    } else {
      last.dish = { name: last.body, price: row.body, description: "" };
    }
  }
  return joined;
}

/** The shape the review editor and the import already use. */
export function toExtractedMenu(
  categories: ParsedCategory[],
  venueName: string,
  currency: string,
): ExtractedMenu {
  return {
    restaurant_name: venueName,
    currency,
    categories: categories.map(({ name, items }) => ({
      name,
      items: items.map((item) => ({
        ...item,
        category: name,
        allergens: [],
        dietary_tags: [],
        add_ons: [],
      })),
    })),
  };
}
