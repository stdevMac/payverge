import fs from "node:fs";
import path from "node:path";
import { storefrontLocales } from "../localeRegistry";

const message = (locale: string): string =>
  JSON.parse(
    fs.readFileSync(
      path.join(__dirname, "..", "guest-messages", `${locale}.json`),
      "utf8",
    ),
  ).paymentStatus.timedOutBody;

// The check goes on after the wait, and guests have no payment history or
// support contact. The old text gave a 5-minute limit and sent them to both.
it.each([...storefrontLocales])(
  "%s says a slow payment is still being checked",
  (locale) => {
    expect(message(locale)).toContain("{method}");
    expect(message(locale)).not.toMatch(/\d/);
  },
);
