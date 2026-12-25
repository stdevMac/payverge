import { parseExtractedPrice } from "@/components/business/MenuBuilder/AIMenuOnboarding/MenuReviewEditor.transform";
import { parseMenuList } from "./menuListParser";

/** Null when the review stops the import and asks for the price. */
function read(line: string, currency: string) {
  const dishes = parseMenuList(line, "Menu", currency).flatMap(({ items }) => items);
  expect(dishes).toHaveLength(1);
  return {
    name: dishes[0].name,
    price: parseExtractedPrice(dishes[0].price, currency) || null,
  };
}

describe("prices as people write them", () => {
  it.each<[string, string, string, number]>([
    // United States
    ["Ice cream .75", "USD", "Ice cream", 0.75],
    ["Cookie $.75", "USD", "Cookie", 0.75],
    ["Cookie $ .75", "USD", "Cookie", 0.75],
    ["Ice cream (per scoop) .75", "USD", "Ice cream (per scoop)", 0.75],
    ["Mint $0.50", "USD", "Mint", 0.5],
    ["Spaghetti bolognese $16.", "USD", "Spaghetti bolognese", 16],
    ["Spaghetti bolognese 16.", "USD", "Spaghetti bolognese", 16],
    ["Soda.....$2.50.", "USD", "Soda", 2.5],
    ["Soda.....$.75", "USD", "Soda", 0.75],
    ["Soda ........ .75", "USD", "Soda", 0.75],
    ["Soda.....2.50", "USD", "Soda", 2.5],
    ["Soda....75", "USD", "Soda", 75],
    ["Prime rib $1,250", "USD", "Prime rib", 1250],
    ["Oysters $3 each", "USD", "Oysters", 3],
    ["Oysters 3 ea.", "USD", "Oysters", 3],
    ["Burger $12*", "USD", "Burger", 12],
    ["Burger 12 (v)", "USD", "Burger (v)", 12],
    ["Coffee 12 oz 3.50", "USD", "Coffee 12 oz", 3.5],
    ["#4 Club sandwich 11", "USD", "#4 Club sandwich", 11],
    ["Malbec 2019 45", "USD", "Malbec 2019", 45],
    ["House Tea$3", "USD", "House Tea", 3],
    ["TACO BBQ 5", "USD", "TACO BBQ", 5],
    ["Heineken 330 5", "USD", "Heineken 330", 5],
    ["Wings (6) 9", "USD", "Wings (6)", 9],
    // Europe
    ["Café ,50", "EUR", "Café", 0.5],
    ["Schnitzel 12-", "EUR", "Schnitzel", 12],
    ["Schnitzel 12.-", "CHF", "Schnitzel", 12],
    ["Schnitzel 12,–", "EUR", "Schnitzel", 12],
    ["Schnitzel CHF 24.50", "CHF", "Schnitzel", 24.5],
    ["Schnitzel 8,50 €-", "EUR", "Schnitzel", 8.5],
    ["Paella 1.200,50 €", "EUR", "Paella", 1200.5],
    ["Tortilla 12'50 €", "EUR", "Tortilla", 12.5],
    ["Smørrebrød 95 kr.", "DKK", "Smørrebrød", 95],
    ["Gulyás 2 500 Ft", "HUF", "Gulyás", 2500],
    ["Pierogi 28 zł", "PLN", "Pierogi", 28],
    // The comma is a decimal sign here, not a column of a file.
    ["Bier 0,5 l 4,20", "EUR", "Bier 0,5 l", 4.2],
    ["Bier 0,5l 4,20 €", "EUR", "Bier 0,5l", 4.2],
    ["Agua 1,5 L $2.500,00", "ARS", "Agua 1,5 L", 2500],
    ["Pizza tomate,mozzarella 9,50", "EUR", "Pizza tomate,mozzarella", 9.5],
    ["Pizza tomate,mozzarella 9,50 €", "EUR", "Pizza tomate,mozzarella", 9.5],
    ["Steak,fries 1,200", "USD", "Steak,fries", 1200],
    // Argentina and neighbours
    ["Empanada 1.200", "ARS", "Empanada", 1200],
    ["Bife 1.200,50", "ARS", "Bife", 1200.5],
    ["Milanesa $ 9.800", "ARS", "Milanesa", 9800],
    ["Milanesa $9800.-", "ARS", "Milanesa", 9800],
    ["Empanadas x 12 $ 14.000", "ARS", "Empanadas x 12", 14000],
    ["Empanadas x 12 14.000", "ARS", "Empanadas x 12", 14000],
    ["Coca 500 ml 2.500", "ARS", "Coca 500 ml", 2500],
    ["Empanada 900 c/u", "ARS", "Empanada", 900],
    ["Pollo 1/4 - 4500", "ARS", "Pollo 1/4", 4500],
    ["Cerveza 6 4500", "ARS", "Cerveza 6", 4500],
    ["Combo 1 - 900", "ARS", "Combo 1", 900],
    ["Lomo saltado S/.38", "PEN", "Lomo saltado", 38],
    ["Lomito 25.000 Gs.", "PYG", "Lomito", 25000],
    // Mexico
    ["Tacos al pastor $120.00 MXN", "MXN", "Tacos al pastor", 120],
    ["Tacos al pastor $120.00 M.N.", "MXN", "Tacos al pastor", 120],
    ["Pozole 95 pesos", "MXN", "Pozole", 95],
    ["Barbacoa $1,150.00", "MXN", "Barbacoa", 1150],
    // Japan
    ["ラーメン 980円", "JPY", "ラーメン", 980],
    ["ラーメン980円", "JPY", "ラーメン", 980],
    ["ラーメン ￥1,200", "JPY", "ラーメン", 1200],
    ["ラーメン　９８０円", "JPY", "ラーメン", 980],
    ["ラーメン 1,200円（税込）", "JPY", "ラーメン （税込）", 1200],
    ["Ramen ¥1980", "JPY", "Ramen", 1980],
    // Written with a sign or word of its own
    ["Butter chicken Rs. 350/-", "INR", "Butter chicken", 350],
    ["Butter chicken 350/-", "INR", "Butter chicken", 350],
    ["Thali Rs 1,250/-", "INR", "Thali", 1250],
    ["Adana 85 TL", "TRY", "Adana", 85],
    ["Adana 85,50 TL", "TRY", "Adana", 85.5],
    ["Борщ 350 руб.", "RUB", "Борщ", 350],
    ["Борщ - 350 р.", "RUB", "Борщ", 350],
    ["Phở bò 50.000đ", "VND", "Phở bò", 50000],
    ["Phở bò 50.000 đ", "VND", "Phở bò", 50000],
    ["Soda ($3)", "USD", "Soda", 3],
    ["Café (€ 2,50)", "EUR", "Café", 2.5],
    // The number of people stays in the name
    ["Moqueca capixaba para 2 — R$ 1.129,90", "BRL", "Moqueca capixaba para 2", 1129.9],
    // Year-like amounts in currencies where a dish costs that much
    ["Milanesa 1990", "ARS", "Milanesa", 1990],
    ["Ramen 1980", "JPY", "Ramen", 1980],
    ["Milanesa $ 2010", "MXN", "Milanesa", 2010],
  ])("reads %s in %s", (line, currency, name, price) => {
    expect(read(line, currency)).toEqual({ name, price });
  });

  it.each<[string, string]>([
    // No price at all
    ["Shrimp cocktail    MP", "USD"],
    ["Lobster market price", "USD"],
    ["Pesca del día s/p", "ARS"],
    ["Langosta S/M", "ARS"],
    ["Asado a consultar", "ARS"],
    ["Lobster $__", "USD"],
    ["本日の魚 時価", "JPY"],
    // More than one amount
    ["Baby back ribs 19 / 29", "USD"],
    ["Baby back ribs $19 / $29", "USD"],
    ["Pizza 8 12", "USD"],
    ["Pizza $8 $12", "USD"],
    ["Pizza 8.50   12.50", "USD"],
    ["Pizza 10-15", "USD"],
    ["Pizza $10 - $15", "USD"],
    ["Pizza\t8.50\t12.50", "USD"],
    ["Pizza S 8 M 10 L 12", "USD"],
    ["Suco natural P 9,00 M 12,00 G 15,00", "BRL"],
    ["Suco (P) 9,00 (M) 12,00 (G) 15,00", "BRL"],
    ["Suco P - 9,00 M - 12,00 G - 15,00", "BRL"],
    ["Pizza (S) 8 (M) 10 (L) 12", "USD"],
    ["Café chico 900 grande 1200", "ARS"],
    ["Cup 4, bowl 6", "USD"],
    ["Chopp 300 ml 12 / 500 ml 18", "BRL"],
    ["Chopp 300 ml 12 500 ml 18", "BRL"],
    ["Pizza 8 - 12 €", "EUR"],
    ["Soup $5 with bread $8", "USD"],
    ["Burger 12 add bacon 2", "USD"],
    ["Empanadas 2 x 5", "ARS"],
    ["Empanadas 2 x $5", "ARS"],
    ["Tacos 2 for 5", "USD"],
    ["Tacos 3 por 1000", "MXN"],
    ["ラーメン 980円（税込1,078円）", "JPY"],
    // One amount, two readings
    ["Soda.75", "USD"],
    ["Soda..75", "USD"],
    ["Soda 75¢", "USD"],
    ["Asado para 2", "ARS"],
    ["Burger 15 → 12", "USD"],
    ["Milanesa 12 500", "ARS"],
    ["Combo 2 900 Ft", "HUF"],
    ["Combo 2", "USD"],
    ["Café 2€50", "EUR"],
    ["Karak .500", "USD"],
    ["Wine 12.3456", "USD"],
    ["Wine 1.2.3", "USD"],
    ["Milanesa 12k", "ARS"],
    ["Pizza desde 900", "ARS"],
    ["Soda $2 ($3)", "USD"],
    ["Milanesa 1990", "USD"],
    // By weight, not by plate
    ["Jamón 35 €/kg", "EUR"],
    ["Jamón\t35 €/kg", "EUR"],
    ["Ribeye $12/lb", "USD"],
    ["Milanesa Rs. 350/- / 600/-", "INR"],
    // Numbers that are not prices
    ["Nuggets (6)", "USD"],
    ["Agua 500 ml", "ARS"],
    ["Bife 300 GRS", "ARS"],
    ["Wings 6 PCS", "USD"],
    ["IPA 5,5 %", "EUR"],
    ["Empanadas x12", "ARS"],
    ["Pizza 1/4", "ARS"],
    ["Malbec 2019", "USD"],
    ["Merlot 2010", "ARS"],
    ["Since 1985", "USD"],
    ["Since 1985", "ARS"],
    ["Happy hour 18:00", "ARS"],
    ["Open 9:30", "USD"],
    ["Open 9:30-22:00", "USD"],
    ["Lunes a viernes 12 a 15", "ARS"],
    ["Tel 45678901", "ARS"],
    ["Tel: 11 4567-8901", "ARS"],
    ["+1 555 123 4567", "USD"],
    ["(555) 123-4567", "USD"],
    ["555-123-4567", "USD"],
    ["Av. Corrientes 1234", "ARS"],
  ])("asks for the price of %s in %s", (line, currency) => {
    expect(read(line, currency).price).toBeNull();
  });

  it("tells a price from a vintage by the rest of the list", () => {
    const [ramen] = parseMenuList("Gyoza 550\nRamen 1980\nMerlot 2010", "Menu");
    expect(ramen.items.map(({ name, price }) => [name, price])).toEqual([
      ["Gyoza", "550"],
      ["Ramen", "1980"],
      ["Merlot 2010", ""],
    ]);
    const [cafe] = parseMenuList("Café 1899\nTostado 1999\nVino Rutini 2019", "Menu");
    expect(cafe.items.map(({ price }) => price)).toEqual(["1899", "1999", ""]);
    // Next to small prices it is a year, whatever the currency.
    const [cheap] = parseMenuList("Pan 45\nFernet 1999", "Menu", "ARS");
    expect(cheap.items[1]).toMatchObject({ name: "Fernet 1999", price: "" });
  });

  it("asks when a scanned price is by weight", () => {
    expect(parseExtractedPrice("35 €/kg", "EUR")).toBeNull();
    expect(parseExtractedPrice("$ 12 / lb", "USD")).toBeNull();
    expect(parseExtractedPrice("Rs. 350/-", "INR")).toBe(350);
    expect(parseExtractedPrice("85 TL", "TRY")).toBe(85);
  });
});

describe("dishes that must not become categories", () => {
  const outline = (text: string) =>
    parseMenuList(text, "Menu").map(({ name, items }) => [name, items.map((i) => i.name)]);

  it.each([
    "Spaghetti bolognese $16.",
    "Shrimp cocktail MP",
    "Pizza $8 small, $12 large",
    "Agua 500 ml",
    "12.50 Burger",
  ])("%s", (line) => {
    const [mains, ...others] = parseMenuList(`MAINS\nPie 7\n${line}\nMac 12.50`, "Menu");
    expect(others).toEqual([]);
    expect(mains.items).toHaveLength(3);
  });

  it("keeps a plain line in a section when the headings stand out", () => {
    expect(
      outline(
        "DANA'S DINER & GRILL MENU\n~ STARTERS ~\nSoup 5\n2 eggs any style 8\n*** SANDWICHES ***\nClub 11\nPhilly cheesesteak\nReuben 12\n\nLate night\nFries 4",
      ),
    ).toEqual([
      ["STARTERS", ["Soup", "2 eggs any style"]],
      ["SANDWICHES", ["Club", "Philly cheesesteak", "Reuben"]],
      ["Late night", ["Fries"]],
    ]);
  });

  it("starts a common section even when its first dish has no price", () => {
    expect(outline("Starters\nShrimp\nSoup 8")).toEqual([["Starters", ["Shrimp", "Soup"]]]);
  });

  it("leaves out headings and rules that hold no dish", () => {
    expect(outline("Winter menu 2026\n--------\nMains:\nPie 7\n=====")).toEqual([
      ["Mains", ["Pie"]],
    ]);
  });

  it("does not make a section of a description between two dishes", () => {
    const [menu, ...others] = parseMenuList(
      "Milanesa 9000\ncon papas fritas\nBife 8000",
      "Menu",
    );
    expect(others).toEqual([]);
    expect(menu.items[0].description).toBe("con papas fritas");
  });
});

it("does not read a size in the price column as a price", () => {
  const [menu] = parseMenuList("name,price\nWater,500 ml\nCookie,.75\nSoup,$8.", "Menu");
  expect(menu.items.map(({ name, price }) => [name, price])).toEqual([
    ["Water", ""],
    ["Cookie", ".75"],
    ["Soup", "$8."],
  ]);
});

it("puts an unquoted price of a file back together", () => {
  const [menu] = parseMenuList("name,price\nPie,8,50\nSteak,1,200\nLobster,$1,200.50", "Menu");
  expect(menu.items.map(({ price }) => parseExtractedPrice(price, "USD"))).toEqual([
    8.5, 1200, 1200.5,
  ]);
});

it("stays quick on a long line of numbers", () => {
  const started = performance.now();
  parseMenuList(`Soup ${"1.200 / ".repeat(40)}\n${"8 12 ".repeat(70)}x\n${"- ".repeat(2000)}\n${"1.200 ".repeat(400)}`, "Menu");
  expect(performance.now() - started).toBeLessThan(500);
});
