import type { ExtractedMenu } from "@/api/business";

/**
 * Turns a pasted or typed list into menu categories.
 *
 * One dish per line with its price at the end. A line without a price is a
 * category when dishes follow it, and otherwise a dish that still needs a
 * price. Columns separated by tabs, semicolons or commas work too, with or
 * without a header row.
 *
 * A line whose price can be read two ways gets no price, or keeps both amounts,
 * so that the review asks for it. Prices keep the text that was typed. The
 * review editor reads them, so a pasted list and a scanned menu follow the same
 * money rules.
 */
interface ParsedDish {
  name: string;
  /** As typed; empty when the line had no price. */
  price: string;
  description: string;
}

export interface ParsedCategory {
  name: string;
  items: ParsedDish[];
}

// Codes are listed: any three capitals would take "300 GRS" or "BBQ 5".
const CODES =
  "USD|EUR|GBP|ARS|MXN|BRL|CLP|COP|PEN|UYU|PYG|BOB|CRC|GTQ|HNL|NIO|DOP|PAB|CAD|AUD|NZD|JPY|CNY|RMB|KRW|HKD|TWD|SGD|THB|VND|IDR|MYR|PHP|INR|AED|SAR|QAR|KWD|BHD|OMR|JOD|LYD|TND|MAD|EGP|IQD|ILS|TRY|RUB|UAH|PLN|CZK|HUF|RON|BGN|SEK|NOK|DKK|ISK|CHF|ZAR|NGN|KES|GHS|UGX|RWF|XAF|XOF|TL";
const SIGN =
  "(?:(?:US|U|R|RD|A|AU|C|CA|NZ|HK|S|SG|NT|MX|AR|COL|CLP|BZ|J|TT|G)?(?!¢)\\p{Sc}(?:[Ub](?=\\s?\\d))?)";
const CURRENCY = `(?:${SIGN}|[SB]\\/\\.?|${CODES}|M\\.N\\.?|kr\\.?|zł|Kč|Ft|lei|euros?|Gs\\.?|Bs\\.?|Rs\\.?|[Рр]уб\\.?|[Рр]\\.|[Đđ]|Q|원|円|元|[Pp]esos?|PESOS?|[Yy]en|[Dd][oó]lares|[Dd]ollars?)`;
const NUMBER =
  "(?:\\d{1,3}(?:[.,'’\u00a0\u202f]\\d{3})+(?:[.,]\\d{1,2})?|\\d+['’]\\d{2}|\\d+(?:[.,]\\d{1,3})?)";
// ".75" is a price only after a space or a currency sign. After a letter the
// dot may just as well be a separator.
const BARE_DECIMAL = "[.,]\\d{1,3}";
// A space only groups thousands next to a currency: "Combo 2 500" may be the
// dish "Combo 2" for 500.
const SPACED_NUMBER = "\\d{1,3}(?: \\d{3})+(?:[.,]\\d{1,2})?";
const AFTER = "(?![\\p{L}\\d])";
const PRICE = `(?:${CURRENCY}\\s?(?:${SPACED_NUMBER}|${NUMBER}|${BARE_DECIMAL})(?:\\s?${CURRENCY}${AFTER})?|${SPACED_NUMBER}\\s?${CURRENCY}${AFTER}|${NUMBER}(?:\\s?${CURRENCY}${AFTER})?)(?:[.,/]?[-–—])?`;
const BARE_PRICE = `${BARE_DECIMAL}(?:\\s?${CURRENCY}${AFTER})?`;

// "8 / 12", "10-15", "2 x 5" and "2 for 5" hold more than one amount. They are
// kept whole, so that the review asks which price is meant.
const JOINER = "(?:\\s*(?:[\\/|\\-–—~x×&→]|->)\\s*|\\s+(?:for|por|to|or|and|a|o|u|y|e)\\s+)";
// Bounded, because "1.200" matches in two ways and a long row of them would
// take forever.
const MORE = `(?:${JOINER}(?:${PRICE}|${BARE_PRICE})){0,5}`;
const PRICES = `${PRICE}${MORE}`;
const ONLY_PRICE = new RegExp(`^(?:${PRICES}|${BARE_PRICE}${MORE})$`, "u");
// A dot, comma or colon after a digit belongs to that number ("9:30", "1.2.3").
const TRAILING_PRICE = new RegExp(
  `(?:^|\\s)(${PRICES}|${BARE_PRICE}${MORE})$|(?:[…·_=|;]|(?:^|\\D)[.\\-–—:,]|\\D(?=\\p{Sc}))(${PRICES})$`,
  "u",
);
// "Soda ($3)". Without a currency the number may count pieces: "Nuggets (6)".
const PRICE_IN_BRACKETS = new RegExp(`^(.*\\S)\\s*[(（]\\s*(${PRICE})\\s*[)）]$`, "u");
const EARLIER_PRICE = new RegExp(`(?:^|\\s)(${PRICE}|${BARE_PRICE})$`, "u");
// Japanese and Korean lists write "ラーメン980円" without a space.
const GLUED_PRICE = /(?:^|[^\d.,'’])(\d[\d,]*(?:円|원|元))$/u;
const LEADING_PRICE = new RegExp(
  `^(${SIGN}\\s?(?:${SPACED_NUMBER}|${NUMBER}|${BARE_DECIMAL}))\\s+(?=\\p{L})`,
  "u",
);
const HAS_CURRENCY_AMOUNT = new RegExp(
  `${SIGN}\\s?[.,]?\\d|\\d\\s?(?:\\p{Sc}|[円원元]|[Рр]уб|[Рр]\\.|[Đđ]${AFTER})|(?:^|\\P{L})Rs\\.?\\s?\\d|(?:^|\\P{L})(?:${CODES})\\s?\\d|\\d\\s?(?:${CODES})${AFTER}`,
  "u",
);
const HAS_DECIMALS = /\d[.,]\d{2}(?!\d)/;

// Said instead of a price.
const NO_PRICE =
  /(?:^|[\s.…:_\-–—(]+)(?:M\.?P\.?|(?:at |a )?(?:market|mkt\.?) price|[SP]\/[MP]|sin precio|(?:a )?consult(?:ar|e|á)|seg[uú]n (?:mercado|peso)|precio (?:de|del|seg[uú]n) (?:el )?(?:mercado|d[ií]a)|ask (?:your |the )?(?:server|waiter)|TB[AD]|N\/A|時価|\p{Sc}\s?[-–—_?]+)\)?$/iu;
const EACH = /\s*(?:each|ea\.?|c\/u\.?|cada un[oa]|p\.?\/?p\.)$/i;
const NOTE = /\s*([(（][^()（）\d]*[)）])$/u;
const SIZE =
  /\d\s?(?:ml|mls|cl|cc|l|lts?|litros?|liters?|litres?|oz|gr?|grs|grams?|gramos|kgs?|kilos?|lbs?|cms?|mm|in|inch|["”]|pcs?|pzas?|pz|uds?|un|u|unidades|k|mil|万|%|°|º)\.?$|(?:^|\s|\()[x×]\s?\d+\)?$|(?:^|\s)[13]\/[234]$/iu;
const FRACTION = /^[13]\/[234]$/;
const TIME = /\d{1,2}:\d{2}(?:\s?(?:h|hs|hrs|am|pm|a\.m\.|p\.m\.))?$/i;
const PHONE =
  /(?:\+\d|\(\d{2,5}\)\s?\d)[\d\s()-]{5,}$|(?:^|[^\p{L}])(?:tel|tel[eé]fono|phone|call|cel|whats\s?app|llam[aeá]\p{L}*)(?!\p{L}).*\d[\d\s()-]{4,}$|\d{3,4}[- ]\d{3,4}[- ]\d{4}$|(?:^|\s)\d{3,4}-\d{4}$|(?:^|[^\d.,])\d{7,}$/iu;
const ADDRESS = /^(?:av\.|avenida|calle|address|direcci[oó]n)\s/i;
const YEAR = /^(?:19[5-9]\d|20[0-4]\d)$/;
const WINE =
  /vino|wine|vintage|cosecha|malbec|merlot|cabernet|syrah|shiraz|pinot|rioja|ribera|tempranillo|chardonnay|sauvignon|riesling|bordeaux|champagne|cava|prosecco|reserva/i;
/** "Combo 2": the number names the dish. */
const NUMBERED = /(?:^|\s)(?:combo|promo|opci[oó]n|option|n[º°]|no\.|nro\.?|#)$/i;
const NUMBERED_MENU = /(?:^|\s)(?:men[uú]|set|plato|plate)$/i;
const FROM = /(?:^|\s)(?:from|desde|a partir de|ab|now|ahora)$/i;
const EXTRA = /\d.*(?:\+|(?:^|[^\p{L}])(?:add|extra|plus|agreg\p{L}*|adicional|suplemento|supplement)(?!\p{L}))/iu;
const SIZE_WORD =
  "(?:s|m|l|xl|sm|md|lg|small|medium|large|half|full|glass|bottle|cup|bowl|pint|gl|btl|chic[oa]|median[oa]|grande|media|entera|copa|botella|jarra)";
const PRICE_PER_SIZE = new RegExp(
  `(?:^|[^\\p{L}])${SIZE_WORD}\\)?[\\s:\\-–—]+${NUMBER}(?=[\\s,;/]).*[^\\p{L}]${SIZE_WORD}\\)?$`,
  "iu",
);

/** "Suco P 9,00 M 12,00 G": small, medium and large in Portuguese. Capitals only. */
const PRICE_PER_LETTER = new RegExp(
  `(?:^|\\s)\\(?(?:P|M)\\)?[\\s:\\-–—]+${NUMBER}(?=[\\s,;/]).*\\s\\(?(?:M|G|GG)\\)?$`,
);

/** "Chopp 300 ml 12 / 500 ml": a size with its own amount, and one without. */
const UNIT = "(?:ml|cl|cc|l|lts?|litros?|liters?|litres?|oz|gr?|grs|kgs?|cm)";
const PRICE_PER_MEASURE = new RegExp(
  `\\d\\s?${UNIT}\\.?[\\s:\\-–—]+${NUMBER}(?=[\\s,;/|]).*\\d\\s?${UNIT}\\.?$`,
  "iu",
);
const STARTS_WITH_CURRENCY = new RegExp(`^${CURRENCY}\\s?[.,]?\\d`, "u");

const LEADERS = /[\s.…·_\-–—:=|,;>→]+$/u;
const BULLET = /^(?:[•●▪◦‣*·]|[-–—](?=\s)|\d{1,3}[.)](?=\s))\s*/u;
const DECORATION = "[~*=_\\-–—•·★☆✦]+";
const DECORATED = new RegExp(`^${DECORATION}\\s*(.*?)\\s*${DECORATION}$`, "u");
const HEADING_WORDS =
  /^(?:starters|appetizers|small plates|mains|main courses|entrees|entrées|desserts|drinks|beverages|soft drinks|hot drinks|sides|salads|soups|sandwiches|burgers|pizzas|pastas|breakfast|brunch|kids(?:'? menu)?|wines|beers|cocktails|entradas|entrantes|principales|platos principales|segundos|postres|bebidas|tragos|vinos|cervezas|c[oó]cteles|ensaladas|sopas|hamburguesas|guarniciones|desayunos|minutas|tacos|antojitos)$/i;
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

/** Puts "8,50" and "1,200" back together when a comma file did not quote its prices. */
function rejoinDecimals(cells: string[], expected: number): string[] {
  const joined = [...cells];
  for (let i = 0; i < joined.length - 1 && joined.length > expected; i += 1) {
    if (/\d$/.test(joined[i]) && ONLY_PRICE.test(joined[i]) && /^(?:\d{2}|\d{3}(?:\.\d{1,2})?)$/.test(joined[i + 1])) {
      joined.splice(i, 2, `${joined[i]},${joined[i + 1]}`);
    }
  }
  return joined;
}

const isPriceText = (text: string) =>
  ONLY_PRICE.test(text) || ONLY_PRICE.test(text.replace(/[\s.,;:*]+$/, ""));

/** Near enough to compare two amounts; the review reads the real one. */
function roughValue(price: string): number {
  const digits = price.replace(/[^\d.,]/g, "").replace(/[.,]+$/, "");
  const [, whole, cents] = /^(.*?)(?:[.,](\d{1,2}))?$/.exec(digits) ?? [];
  return Number(`${(whole ?? "").replace(/\D/g, "") || 0}.${cents ?? 0}`);
}

type Split = { name: string; price: string };

/**
 * Takes the price off the end of a line. An empty price means that there is an
 * amount, but not one that can be trusted: the owner is asked for it.
 */
function splitTrailingPrice(text: string): Split | null {
  const unsure = { name: text, price: "" };
  const match = TRAILING_PRICE.exec(text) ?? GLUED_PRICE.exec(text);
  if (!match) return null;
  const typed = match[1] ?? match[2];
  const before = text.slice(0, text.length - typed.length);
  const name = before.replace(LEADERS, "").trim();
  const price = typed.trim().replace(/(\d)['’](\d{2})(?!\d)/, "$1,$2");
  if (!name) return null;
  const isPlain = /^\d+$/.test(price);

  // "Empanadas x 12" counts pieces and "Pizza 1/2" is a size.
  if ((/(?:^|\s)[x×]$/i.test(name) && isPlain) || FRACTION.test(price)) return unsure;
  // "Combo 1 - 900", "Pollo 1/4 - 4500" and "Moqueca para 2 — R$ 90": the first
  // number is in the name. A range has its sign on both amounts, or behind.
  const labelled = /^([13]\/[234]|\d{1,2})\s*[-–—]\s*(.+)$/.exec(price);
  if (labelled && (FRACTION.test(labelled[1]) || NUMBERED.test(name) || NUMBERED_MENU.test(name) || STARTS_WITH_CURRENCY.test(labelled[2]))) {
    return { name: `${name} ${labelled[1]}`, price: labelled[2] };
  }
  // "Soda.75" may be 0.75 or 75. A row of dots is only a leader.
  const dots = /\.*$/.exec(before)?.[0].length ?? 0;
  if (/^\d{1,3}(?!\d)/.test(price) && (dots === 1 || dots === 2)) return unsure;

  if (isPlain && price.length <= 2 && (NUMBERED.test(name) || /^men[uú]$/i.test(name))) return unsure;
  if (isPlain && price.length <= 2 && /(?:^|\s)(?:para|for|serves)$/i.test(name)) return unsure;
  if (FROM.test(name) || EXTRA.test(name) || PRICE_PER_SIZE.test(name) || PRICE_PER_LETTER.test(name) || PRICE_PER_MEASURE.test(name)) return unsure;
  // "Combo 2 900 Ft", "Coca 500 900 $"
  if (/^\d{1,3} \d{3}/.test(price) && (NUMBERED.test(name) || /^\d{3} /.test(price))) return unsure;

  const earlier = EARLIER_PRICE.exec(name);
  if (earlier) {
    const first = earlier[1];
    const rest = name.slice(0, earlier.index).replace(LEADERS, "").trim();
    const isPartOfName =
      /^\d{1,4}$/.test(first) &&
      (YEAR.test(first) ||
        NUMBERED.test(rest) ||
        NUMBERED_MENU.test(rest) ||
        /(?:^|\s)[x×]$/i.test(rest) ||
        // "Cerveza 6 4500", "Heineken 330 5"
        (Number(first) >= 100 && roughValue(price) * 10 <= Number(first)) ||
        (roughValue(price) >= 1000 && Number(first) * 10 <= roughValue(price)));
    if (!isPartOfName) {
      // "Milanesa 12 500" may be 12500; "Pizza 8 12" is two prices.
      return rest && !/^\d{3}(?!\d)|^[.,]/.test(price)
        ? { name: rest, price: `${first} / ${price}` }
        : unsure;
    }
  } else if (HAS_CURRENCY_AMOUNT.test(name)) return unsure;
  return { name, price };
}

function dishFromCells(cells: string[]): ParsedDish | null {
  const filled = cells.filter(Boolean);
  if (filled.length < 2) return null;
  const prices = filled.filter((cell, i) => i > 0 && isPriceText(cell));
  if (prices.length === 0) return null;
  const rest = filled.filter((cell, i) => i === 0 || !isPriceText(cell));
  // A number in the first column is the number of the dish.
  if (/^\d+$/.test(rest[0]) && rest.length > 1) rest.splice(0, 2, `${rest[0]} ${rest[1]}`);
  return {
    name: rest[0],
    price: prices.join(" / "),
    description: rest.slice(1).join(", "),
  };
}

function readDish(line: string): ParsedDish | null {
  for (const delimiter of ["\t", ";"]) {
    if (!line.includes(delimiter)) continue;
    const dish = dishFromCells(splitColumns(line, delimiter));
    if (dish) return dish;
  }
  let text = line.replace(/\t+/g, " ").trim();
  const needsPrice = (name: string): ParsedDish => ({ name, price: "", description: "" });
  // Not a menu line, and slow to search.
  if (text.length > 400) return needsPrice(text);
  const bracketed = PRICE_IN_BRACKETS.exec(text);
  if (bracketed && HAS_CURRENCY_AMOUNT.test(bracketed[2])) {
    text = `${bracketed[1]} ${bracketed[2]}`;
  }
  // "Soup,with bread,8.50" is a file; "Flan, with cream 3500" is a sentence.
  let isNumberCut = false;
  if (/^"|,(?=[^\s\d])|,\s*\p{Sc}?\d[^,]*,/u.test(text)) {
    const cells = splitColumns(text, ",");
    // "Beer 0,5 l 4,20" and "Pizza tomato,ham 9,50" have decimal commas.
    isNumberCut = cells.some((cell, i) => i > 0 && /^\d/.test(cell) && /\d$/.test(cells[i - 1]));
    const dish = isNumberCut ? null : dishFromCells(cells);
    if (dish && !dish.price.includes(" / ")) return dish;
  }
  // A price alone goes to the dish above it.
  if (isPriceText(text)) return null;

  const spoken = NO_PRICE.exec(text);
  // In "8,50 €-" the sign belongs to the number.
  if (spoken && !(/\p{Sc}/u.test(spoken[0]) && /\d$/.test(text.slice(0, spoken.index)))) {
    const name = text.slice(0, spoken.index).replace(LEADERS, "").trim();
    return name ? needsPrice(HAS_CURRENCY_AMOUNT.test(name) ? text : name) : null;
  }
  if (PHONE.test(text) || ADDRESS.test(text)) return needsPrice(text);
  if (TIME.test(text)) return null;

  let split = splitTrailingPrice(text);
  if (!split) {
    // "$16.", "$3 each", "12 (v)", "12*"
    const plain = text.replace(/[\s.,;:!*]+$/, "").replace(EACH, "");
    const note = NOTE.exec(plain);
    split = splitTrailingPrice(note ? plain.slice(0, note.index) : plain);
    if (split && note) split.name = `${split.name} ${note[1]}`;
  }
  if (!split) {
    const leading = LEADING_PRICE.exec(text);
    const name = leading ? text.slice(leading[0].length).trim() : "";
    if (leading && !HAS_CURRENCY_AMOUNT.test(name)) {
      split = { name, price: leading[1].trim() };
    }
  }
  if (split) return { ...split, description: "" };
  return isNumberCut || HAS_CURRENCY_AMOUNT.test(text) || HAS_DECIMALS.test(text) || SIZE.test(text)
    ? needsPrice(text)
    : null;
}

/** Currencies in which a dish commonly costs about two thousand. */
const IN_THOUSANDS = new Set(["ARS", "CLP", "COP", "CRC", "HUF", "JPY", "KRW", "NGN", "XAF", "XOF"]);
const FOUNDED = /(?:^|\s)(?:since|est\.?|established|fundad[oa]|anno)(?: en| in)?$/i;

/** "Malbec 2019" is a vintage, unless the list is priced in such amounts. */
function moveYearsToNames(rows: Row[], currency: string) {
  const dishes = rows.flatMap(({ dish }) => (dish ? [dish] : []));
  const others = dishes.filter(({ price }) => price && !YEAR.test(price));
  // The other prices tell; with none to compare, the currency does.
  const isInThousands = others.length
    ? others.some(({ price }) => roughValue(price) >= 500)
    : IN_THOUSANDS.has(currency);
  let section = "";
  for (const { body, dish } of rows) {
    if (!dish) {
      section = body;
      continue;
    }
    if (!YEAR.test(dish.price)) continue;
    const isPrice =
      isInThousands &&
      !FOUNDED.test(dish.name) &&
      !WINE.test(`${section} ${dish.name}`);
    if (isPrice) continue;
    dish.name = `${dish.name} ${dish.price}`;
    dish.price = "";
  }
}

const hasLowercase = (text: string) => text !== text.toUpperCase();
/** "Winter menu 2026", "Carta 2026" */
const isMenuTitle = (text: string) =>
  /(?:^|\s)(?:menu|menú|carta)\s+(?:19|20)\d{2}$/i.test(text);
const isShouted = (text: string) =>
  /\p{L}{3}/u.test(text) && text === text.toUpperCase();

export function parseMenuList(
  text: string,
  fallbackCategory: string,
  /** Of the restaurant; it tells a price from a year when nothing else does. */
  currency = "",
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

  const allLines = text
    // Full-width digits and punctuation, as typed on a Japanese keyboard.
    .replace(/[０-９．，：／－]/g, (c) => String.fromCharCode(c.charCodeAt(0) - 0xfee0))
    .split(/\r\n?|\n/)
    .map((line) => line.replace(/\ufeff/g, "").replace(/^ +| +$/g, ""));
  // A line of dashes separates sections, as an empty one does.
  const hasText = (line: string) => /[\p{L}\p{N}]/u.test(line);
  const lines = allLines.filter(hasText);
  const afterGap = allLines.flatMap((line, i) =>
    hasText(line) ? [i > 0 && !hasText(allLines[i - 1])] : [],
  );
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
      const price = at("price");
      // "500 ml" in the price column is not 500.
      const isPrice = !/\d/.test(price) || isPriceText(price);
      categoryNamed(at("category") || fallbackCategory).items.push({
        name: at("name"),
        price: isPrice ? price : "",
        description: [at("description"), isPrice ? "" : price].filter(Boolean).join(", "),
      });
    }
    return categories;
  }

  const rows = joinLonePrices(lines.map((line, i): Row => {
    // "#1 Burger" is a number, "# Burgers" a heading.
    const hash = /^\s*#+\s*(?!\d|\s)/.exec(line);
    const inner = line.slice(hash?.[0].length ?? 0).trim();
    const decorated = DECORATED.exec(inner)?.[1];
    const plain = inner.replace(/\*\*/g, "").replace(BULLET, "");
    const dish = hash || isMenuTitle(plain) ? null : readDish(plain);
    const body = !dish && decorated ? decorated : plain;
    const marked =
      !dish && (Boolean(hash) || Boolean(decorated) || /:$/.test(body) || isMenuTitle(body));
    return { body, dish, marked, afterGap: afterGap[i] };
  }));
  moveYearsToNames(rows, currency);
  const mixedCase = rows.some(({ dish }) => dish && hasLowercase(dish.name));
  const isStrong = ({ body, dish, marked }: Row) =>
    !dish && (marked || (mixedCase && isShouted(body)));
  // Where headings stand out, a plain line in a section is a dish without a price.
  const headingsStandOut =
    rows.filter((row, i) => isStrong(row) && rows[i + 1]?.dish).length > 1;

  let current: ParsedCategory | null = null;
  let afterHeading = false;
  rows.forEach((row, i) => {
    const { body, dish } = row;
    if (dish) {
      current ??= categoryNamed(fallbackCategory);
      current.items.push(dish);
      afterHeading = false;
      return;
    }
    const name = body.replace(/[\s:]+$/, "").trim();
    if (!name) return;
    const next = rows[i + 1];
    const strong = isStrong(row);
    const last = current?.items[current.items.length - 1];
    const isLowercaseUnderDish =
      last && !row.afterGap && /^[(\p{Ll}]/u.test(name) && /^\p{Lu}/u.test(last.name);
    const describes =
      isLowercaseUnderDish &&
      (!next?.dish || /^(?:\(|(?:con|with|y|and|served|servid[oa]s?|en|in)\s)|,/iu.test(name));
    if (describes && !strong && !HEADING_WORDS.test(name)) {
      last.description = [last.description, name].filter(Boolean).join(" ");
      return;
    }
    const startsSection =
      next?.dish && !afterHeading && (!headingsStandOut || !current || row.afterGap);
    if (next && !isPriceText(name) && (strong || HEADING_WORDS.test(name) || startsSection)) {
      current = categoryNamed(name);
      afterHeading = strong || HEADING_WORDS.test(name);
      return;
    }
    current ??= categoryNamed(fallbackCategory);
    current.items.push({ name, price: "", description: "" });
    afterHeading = false;
  });
  // The title of the menu, and headings that nothing follows.
  return categories.filter(({ items }) => items.length > 0);
}

interface Row {
  body: string;
  dish: ParsedDish | null;
  marked: boolean;
  /** An empty line, or one of dashes, stands above it. */
  afterGap: boolean;
}

const isLonePrice = (text: string) => isPriceText(text) || NO_PRICE.test(text);
const lonePrice = (text: string) => (isPriceText(text) ? text : "");

/**
 * Text copied from a PDF or a web page often has the price on its own line,
 * under the dish or under its description. Gives it back to that dish.
 */
function joinLonePrices(rows: Row[]): Row[] {
  const joined: Row[] = [];
  for (const row of rows) {
    const last = joined[joined.length - 1];
    // "Bife 300 g" has a number, but its price can still follow.
    const canTakePrice =
      last && !last.marked &&
      (!last.dish || (last.dish.price === "" && SIZE.test(last.body)));
    if (row.dish || !canTakePrice || !isLonePrice(row.body)) {
      joined.push(row);
      continue;
    }
    const above = joined[joined.length - 2];
    if (above && !above.dish && !above.marked && /^[(\p{Ll}]|,\s/u.test(last.body)) {
      joined.pop();
      above.dish = { name: above.body, price: lonePrice(row.body), description: last.body };
    } else {
      last.dish = { name: last.body, price: lonePrice(row.body), description: "" };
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
