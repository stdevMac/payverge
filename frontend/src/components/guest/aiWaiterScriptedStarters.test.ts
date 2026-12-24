import fs from "fs";
import { getScriptedStarters } from "./aiWaiterScriptedStarters";

const questions = ["Good today?", "Vegetarian options?", "Best dish?", "Desserts?"];

it("offers the vegetarian question only when the owner labelled a dish", () => {
  // A meatless name is not a label.
  const unlabelled = [{ name: "Starters", items: [{ name: "Veggie salad" }] }];
  expect(getScriptedStarters(questions, unlabelled)).toEqual([
    { question: "Starters" },
  ]);

  const labelled = [
    {
      name: "Mains",
      items: [
        { name: "Risotto", dietary_tags: ["vegetarian"] },
        { name: "Falafel", dietary_tags: ["vegan", "spicy"] },
        { name: "Steak", dietary_tags: ["gluten-free"] },
      ],
    },
  ];
  expect(getScriptedStarters(questions, labelled)[0]).toEqual({
    question: "Vegetarian options?",
    vegetarianDishes: ["Risotto", "Falafel"],
  });
});

it("leaves sold-out dishes out of the vegetarian answer", () => {
  const dish = (id: string, extra = {}) => ({
    id,
    name: id,
    dietary_tags: ["vegan"],
    ...extra,
  });
  const menu = [
    {
      name: "Mains",
      items: [
        dish("on"),
        dish("off", { is_available: false }),
        dish("no-stock", { inventory_status: "out_of_stock" }),
        dish("paused"),
        dish("closed"),
      ],
    },
  ];
  const [starter] = getScriptedStarters(questions, menu, {
    paused: { state: "manual_disabled", orderable: false },
    closed: { state: "business_closed", orderable: false },
  });
  expect(starter.vegetarianDishes).toEqual(["on", "closed"]);
});

it("offers up to three categories that have dishes", () => {
  const menu = ["A", "B", "C", "D"].map((name) => ({
    name,
    items: name === "A" ? [] : [{ name: "x" }],
  }));
  expect(getScriptedStarters(questions, menu).map((s) => s.question)).toEqual([
    "B",
    "C",
    "D",
  ]);
  expect(getScriptedStarters(questions, [])).toEqual([]);
});

it("keeps the vegetarian question second in every language", () => {
  const dir = `${__dirname}/../../i18n/guest-messages`;
  const veg =
    /veg|vej|weg|نبات|शाकाहारी|ベジタリアン|채식|вегет|มังสวิรัติ|chay|素食|végé/i;
  for (const file of fs.readdirSync(dir).filter((f) => /^[a-zA-Z-]+\.json$/.test(f))) {
    const { aiWaiter } = JSON.parse(fs.readFileSync(`${dir}/${file}`, "utf8"));
    expect([file, aiWaiter.starterQuestions[1]]).toEqual([
      file,
      expect.stringMatching(veg),
    ]);
  }
});
