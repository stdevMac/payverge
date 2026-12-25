import { findSameName, freeTableName, nextTableName } from "./tableNames";

describe("table names", () => {
  it("finds a repeated name whatever its case", () => {
    expect(findSameName(" table 1 ", ["Bar", "Table 1"])).toBe("Table 1");
    expect(findSameName("Table 11", ["Table 1"])).toBeUndefined();
    expect(findSameName("  ", ["", "Bar"])).toBeUndefined();
  });

  it("suggests the next free number", () => {
    expect(freeTableName("Table 1", ["Table 1", "Table 2"])).toBe("Table 3");
    expect(freeTableName("Table 1", ["Table 1", "Table 3"])).toBe("Table 2");
    expect(freeTableName("Patio", ["patio"])).toBe("Patio 2");
    expect(freeTableName("T09", ["T09"])).toBe("T10");
    expect(freeTableName("Bar", ["Table 1"])).toBe("Bar");
  });

  it("continues the venue's own numbering", () => {
    expect(nextTableName([], "Mesa 1")).toBe("Mesa 1");
    expect(nextTableName(["Table 1", "Table 2"], "Table 1")).toBe("Table 3");
    expect(nextTableName(["Table 1", "Patio 4", "Bar"], "Table 1")).toBe("Patio 5");
    expect(nextTableName(["Bar"], "Table 1")).toBe("Table 1");
  });
});
