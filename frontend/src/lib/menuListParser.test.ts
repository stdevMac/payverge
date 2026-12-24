import { parseExtractedPrice } from "@/components/business/MenuBuilder/AIMenuOnboarding/MenuReviewEditor.transform";
import { parseMenuList, toExtractedMenu } from "./menuListParser";

const one = (line: string) => {
  const [category] = parseMenuList(line, "Menu");
  expect(category.items).toHaveLength(1);
  return category.items[0];
};

describe("one line, one dish", () => {
  it.each([
    // line, currency, name, price
    ["Milanesa napolitana  12.500", "ARS", "Milanesa napolitana", 12500],
    ["Milanesa $12.500", "ARS", "Milanesa", 12500],
    ["Milanesa $ 12.500,50", "ARS", "Milanesa", 12500.5],
    ["Milanesa $12 500", "ARS", "Milanesa", 12500],
    ["Empanada de carne 9500", "ARS", "Empanada de carne", 9500],
    ["Tortilla 8,50 €", "EUR", "Tortilla", 8.5],
    ["Café con leche: 2,20€", "EUR", "Café con leche", 2.2],
    ["Soup 8", "USD", "Soup", 8],
    ["Soup ........ 8.50", "USD", "Soup", 8.5],
    ["Soup - $8.50", "USD", "Soup", 8.5],
    ["Soup\t8.50", "USD", "Soup", 8.5],
    ["Wagyu $1,250.00", "USD", "Wagyu", 1250],
    ["Lomo US$ 25", "USD", "Lomo", 25],
    ["Lomo 25 USD", "USD", "Lomo", 25],
    ["Feijoada R$ 45,90", "BRL", "Feijoada", 45.9],
    ["Ramen 1200", "JPY", "Ramen", 1200],
    ["Lomo saltado S/ 38", "PEN", "Lomo saltado", 38],
    ["Kebab 1.250", "KWD", "Kebab", 1.25],
    ["$12 Pizza", "USD", "Pizza", 12],
    ["Combo 2 900", "ARS", "Combo 2", 900],
    ["Agua 1,5 L 900", "ARS", "Agua 1,5 L", 900],
    ["• Flan, con crema 3500", "ARS", "Flan, con crema", 3500],
    ["1. Burger 10", "USD", "Burger", 10],
    ["Coca-Cola 3", "USD", "Coca-Cola", 3],
  ])("%s", (line, currency, name, price) => {
    const dish = one(line);
    expect(dish.name).toBe(name);
    expect(parseExtractedPrice(dish.price, currency)).toBe(price);
  });

  it.each(["Agua 500ml", "Vino 750 ml", "Empanadas x 12", "Media pizza 1/2", "7Up"])(
    "does not take a size for a price: %s",
    (line) => expect(one(line)).toMatchObject({ name: line, price: "" }),
  );

  it("keeps two prices together, so the review asks for one", () => {
    const dish = one("Pizza 8 / 12");
    expect(dish).toMatchObject({ name: "Pizza", price: "8 / 12" });
    expect(parseExtractedPrice(dish.price, "USD")).toBeNull();
  });
});

describe("categories", () => {
  it("reads a phone-typed list", () => {
    const menu = parseMenuList(
      `Entradas
Empanada 1500
Provoleta 6.200

Principales
Milanesa 12.500
Ensalada

Postres:
Flan 3500`,
      "Menú",
    );
    expect(
      menu.map(({ name, items }) => [name, items.map((i) => [i.name, i.price])]),
    ).toEqual([
      ["Entradas", [["Empanada", "1500"], ["Provoleta", "6.200"]]],
      ["Principales", [["Milanesa", "12.500"], ["Ensalada", ""]]],
      ["Postres", [["Flan", "3500"]]],
    ]);
  });

  it("never drops a dish without a price", () => {
    const menu = parseMenuList("Drinks:\nWater\nSoda 3\nTea", "Menu");
    expect(menu).toHaveLength(1);
    expect(menu[0].items.map((i) => i.name)).toEqual(["Water", "Soda", "Tea"]);
  });

  it("takes a line in capitals as a category", () => {
    const menu = parseMenuList("BEBIDAS\nAgua\nGaseosa 300", "Menú");
    expect(menu.map((c) => [c.name, c.items.length])).toEqual([["BEBIDAS", 2]]);
  });

  it("puts dishes before any category under the fallback name", () => {
    expect(parseMenuList("Soup 8\nBread 2", "Menu")).toMatchObject([
      { name: "Menu", items: [{ name: "Soup" }, { name: "Bread" }] },
    ]);
  });

  it("joins a category that is written twice", () => {
    const menu = parseMenuList("Drinks\nWater 1\nFood\nPie 2\ndrinks\nTea 3", "Menu");
    expect(menu.map((c) => [c.name, c.items.length])).toEqual([
      ["Drinks", 2],
      ["Food", 1],
    ]);
  });

  it("reads a lowercase line under a dish as its description", () => {
    expect(one("Milanesa 9000\ncon papas fritas")).toMatchObject({
      description: "con papas fritas",
    });
  });

  it("gives a price on its own line back to the dish above it", () => {
    const [menu] = parseMenuList(
      "Margherita\nTomato, mozzarella, basil\n$12.50\nCarbonara\n$14\nWater 2",
      "Menu",
    );
    expect(menu.items).toEqual([
      { name: "Margherita", price: "$12.50", description: "Tomato, mozzarella, basil" },
      { name: "Carbonara", price: "$14", description: "" },
      { name: "Water", price: "2", description: "" },
    ]);
  });

  it.each(["25.000 Gs", "25.000 Gs.", "35 Bs", "Rs. 200", "9,000원"])(
    "knows the written currency in %s",
    (price) => expect(one(`Lomito ${price}`)).toMatchObject({ name: "Lomito", price }),
  );

  it("returns nothing for empty text", () => {
    expect(parseMenuList(" \n\n", "Menu")).toEqual([]);
  });
});

describe("columns", () => {
  it("follows a header row, in any order and language", () => {
    const menu = parseMenuList(
      `categoría;plato;descripción;precio
Entradas;Empanada;De carne;1.500,00
Bebidas;Agua;;900
Bebidas;Vino;;`,
      "Menú",
    );
    expect(menu).toEqual([
      { name: "Entradas", items: [{ name: "Empanada", description: "De carne", price: "1.500,00" }] },
      {
        name: "Bebidas",
        items: [
          { name: "Agua", description: "", price: "900" },
          { name: "Vino", description: "", price: "" },
        ],
      },
    ]);
  });

  it("reads quoted and unquoted decimal commas in a comma file", () => {
    const [menu] = parseMenuList('name,price\n"Soup, hot","8,50"\nPie,7,25', "Menu");
    expect(menu.items.map((i) => [i.name, i.price])).toEqual([
      ["Soup, hot", "8,50"],
      ["Pie", "7,25"],
    ]);
  });

  it.each([
    ["Soup,8.50", "Soup", "8.50", ""],
    ["Soup,8,50", "Soup", "8,50", ""],
    ["Soup,with bread,8.50", "Soup", "8.50", "with bread"],
    ["Soup\twith bread\t8.50", "Soup", "8.50", "with bread"],
    ["Soup\t8.50\twith bread", "Soup", "8.50", "with bread"],
    ['"Soup, hot",8.50', "Soup, hot", "8.50", ""],
  ])("works without a header: %s", (line, name, price, description) => {
    expect(one(line)).toEqual({ name, price, description });
  });
});

it("hands the list to the review editor in its own shape", () => {
  const menu = toExtractedMenu(parseMenuList("Mains\nPie 7", "Menu"), "Luna", "USD");
  expect(menu).toMatchObject({
    restaurant_name: "Luna",
    currency: "USD",
    categories: [
      { name: "Mains", items: [{ name: "Pie", price: "7", category: "Mains", add_ons: [] }] },
    ],
  });
});
