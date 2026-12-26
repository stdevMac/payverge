import { guestTextMatchesSearch, normalizeGuestSearch } from "./guestSearch";

describe("guestTextMatchesSearch", () => {
  it.each([
    ["Burger", "Burger "],
    ["Cheese  Burger", " cheese burger"],
    ["Jamón ibérico", "jamon"],
    ["Cafe", "café"],
    ["Piña colada", "pina"],
    ["Smørrebrød", "smorrebrod"],
    ["Smorrebrod", "smørrebrød"],
    ["Kiełbasa", "kielbasa"],
    ["Bún bò, đặc biệt", "dac biet"],
    ["Bœuf bourguignon", "boeuf"],
    ["Weißwurst", "weisswurst"],
    ["Æbleskiver", "aebleskiver"],
    ["Adana Kebabı", "kebabi"],
    ["Izgara köfte", "ızgara"],
    ["김치찌개", "김치"],
    ["पनीर टिक्का", "पनीर"],
    ["ต้มยำกุ้ง", "ต้มยำ"],
  ])("finds %s with %s", (name, query) => {
    expect(guestTextMatchesSearch(name, query)).toBe(true);
  });

  it("does not match a different dish", () => {
    expect(guestTextMatchesSearch("Burger", "pizza")).toBe(false);
    expect(guestTextMatchesSearch(undefined, "pizza")).toBe(false);
  });

  it("treats a blank query as no search", () => {
    expect(guestTextMatchesSearch("Burger", "   ")).toBe(true);
  });

  it("keeps non-Latin vowel signs, which change the word", () => {
    expect(normalizeGuestSearch("कि")).not.toBe(normalizeGuestSearch("क"));
    for (const word of ["पनीर टिक्का", "ต้มยำกุ้ง", "كباب"]) {
      expect(normalizeGuestSearch(word)).toBe(word.normalize("NFD"));
    }
  });
});
