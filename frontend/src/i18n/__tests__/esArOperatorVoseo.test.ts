/** es-AR shows the es text wherever it has no override, so both are read here. */
import fs from "fs";
import path from "path";
import esGuest from "../guest-messages/es.json";
import esArGuest from "../guest-messages/es-AR.json";

const MESSAGES = path.resolve(__dirname, "../messages");

function flatten(node: unknown, prefix: string, out: Record<string, string>) {
  if (typeof node === "string") out[prefix] = node;
  else if (node && typeof node === "object") {
    for (const [key, value] of Object.entries(node)) {
      flatten(value, `${prefix}.${key}`, out);
    }
  }
  return out;
}

function readTier(folder: string): Record<string, string> {
  const out: Record<string, string> = {};
  for (const file of fs.readdirSync(path.join(MESSAGES, folder))) {
    if (!file.endsWith(".json")) continue;
    const text = fs.readFileSync(path.join(MESSAGES, folder, file), "utf8");
    flatten(JSON.parse(text), file.replace(".json", ""), out);
  }
  return out;
}

const operator = { ...readTier("es"), ...readTier("es-ar") };
const guest = { ...flatten(esGuest, "", {}), ...flatten(esArGuest, "", {}) };

// "pégalo", "revísalo", "muéstraselo": the accent sits before the last
// syllable of the verb. Voseo has "pegalo", "revisalo", "mostráselo", and an
// infinitive ("pedírselo") is the same in both.
const TU_WITH_PRONOUN =
  /[áéí](?!r?[smt]e)[^\saáeéiíoóuú]+[aei](?:me|te|se)?(?:lo|la|los|las)(?![\p{L}])/iu;
// "editálo", "ponéle": one pronoun takes no accent.
const WRONG_ACCENT = /\p{L}[áéí](?:lo|la|los|las|le|me)(?![\p{L}])/iu;
// Commands to the reader. Others of this shape also describe what a thing
// does ("Avisa al equipo cuando..."), so only the clear ones are listed.
const TU_COMMAND =
  /(?:^|[.;:,—!¡]\s*|\sy\s)(?:construye|considera|atiende|acota|captura|restablece|nombra|recolecta|llena|llega a clientes|impulsa|promociona|arregla|combina con|combina esta|destaca|obtén|gana puntos|mejora la experiencia|pega el|elige|escribe|agrega|añade|haz|pon|ten|puedes|tienes|quieres|necesitas)(?![\p{L}])/iu;

const found = (texts: Record<string, string>) =>
  Object.entries(texts)
    .filter(
      ([, text]) =>
        TU_WITH_PRONOUN.test(text) ||
        WRONG_ACCENT.test(text) ||
        TU_COMMAND.test(text),
    )
    .map(([key, text]) => `${key}: ${text}`);

it("has no tú form in the operator texts of es-AR", () => {
  expect(found(operator)).toEqual([]);
});

it("has no tú form in the guest texts of es-AR", () => {
  expect(found(guest)).toEqual([]);
});

it("addresses the operator with voseo before the CRM is active", () => {
  expect(operator["crmToggle.activationCard.description"]).toMatch(
    /^Construí relaciones duraderas/,
  );
});
