import fs from "fs";
import path from "path";

describe("guest bill table label", () => {
  const billSource = fs.readFileSync(
    path.resolve(__dirname, "page.tsx"),
    "utf8",
  );

  it("uses guestTableName so \"Mesa 3\" never becomes \"Table Mesa 3\"", () => {
    expect(billSource).toContain('from "@/lib/tableLabel"');
    expect(billSource).toMatch(
      /guestTableName\(\s*t\("bill\.tableLabel"\),\s*tableData\.table\.name/,
    );
    // No bare "label · name" concatenation that doubles "Table Table N"
    expect(billSource).not.toMatch(
      /t\("bill\.tableLabel"\)\} \{tableData\.table\.name\}/,
    );
    expect(billSource).not.toMatch(
      /t\("bill\.tableLabel"\)\} \{tableData\.table\.name/,
    );
  });
});
