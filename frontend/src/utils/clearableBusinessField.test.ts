import { clearableBusinessField } from "./clearableBusinessField";

describe("clearableBusinessField", () => {
  it("leaves an unchanged value out", () => {
    expect(clearableBusinessField("logo", "", undefined)).toEqual({});
    expect(clearableBusinessField("logo", "/a.png", "/a.png")).toEqual({});
    expect(clearableBusinessField("tipping_address", " 0x1 ", "0x1")).toEqual({});
  });

  it("sends a new value and clears with the flag", () => {
    expect(clearableBusinessField("settlement_address", " 0x2 ", "0x1")).toEqual({
      settlement_address: "0x2",
    });
    expect(clearableBusinessField("settlement_address", " ", "0x1")).toEqual({
      clear_settlement_address: true,
    });
    expect(clearableBusinessField("logo", undefined, "/a.png")).toEqual({
      clear_logo: true,
    });
  });
});
