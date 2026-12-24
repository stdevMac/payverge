import fs from "fs";
import path from "path";

/**
 * A NextUI Switch without children points its name at a label node that is not
 * there, so screen readers announce "switch, on" and nothing else. A Select
 * without label or aria-label announces its value but not what it sets. Both
 * have to bring their own name; aria-labelledby on a Select only counts when it
 * points at the Select itself, because otherwise it replaces the value in the
 * announced name.
 */
const SRC = path.join(__dirname, "..");

function sources(dir: string, out: string[] = []): string[] {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) sources(full, out);
    else if (/\.tsx$/.test(entry.name) && !/\.test\./.test(entry.name)) {
      out.push(full);
    }
  }
  return out;
}

/** The opening tag starting at `start`, skipping `>` inside {expressions}. */
function openingTag(src: string, start: number): string {
  let depth = 0;
  for (let i = start; i < src.length; i++) {
    if (src[i] === "{") depth++;
    else if (src[i] === "}") depth--;
    else if (src[i] === ">" && depth === 0) return src.slice(start, i + 1);
  }
  return src.slice(start);
}

describe("Switch and Select names", () => {
  it("gives every switch and select a name", () => {
    const unnamed: string[] = [];
    let seen = 0;
    for (const file of sources(SRC)) {
      const src = fs.readFileSync(file, "utf8");
      for (const match of src.matchAll(/<(Switch|Select)(?=\s)/g)) {
        const tag = openingTag(src, match.index!);
        const isSwitch = match[1] === "Switch";
        if (isSwitch && !tag.endsWith("/>")) continue;
        const named = isSwitch
          ? /aria-label(ledby)?=|\{\.\.\./
          : /\s(aria-)?label=|\{\.\.\.|\sid=(\{\w+\})\s+aria-labelledby=\2/;
        seen++;
        if (!named.test(tag)) {
          const line = src.slice(0, match.index!).split("\n").length;
          unnamed.push(`${path.relative(SRC, file)}:${line}`);
        }
      }
    }
    expect(seen).toBeGreaterThan(0);
    expect(unnamed).toEqual([]);
  });

  // NextUI draws the label inside the trigger, before the value, but names the
  // trigger "value, label". LabelledSelect fixes the order. It must not be used
  // when the label is outside the trigger, where it would drop the label.
  it("uses LabelledSelect exactly when the label is inside the trigger", () => {
    const wrong: string[] = [];
    let seen = 0;
    for (const file of sources(SRC)) {
      if (path.basename(file) === "LabelledSelect.tsx") continue;
      const src = fs.readFileSync(file, "utf8");
      for (const match of src.matchAll(/<(Labelled)?Select(?=\s)/g)) {
        const tag = openingTag(src, match.index!);
        if (!/\slabel=/.test(tag)) continue;
        seen++;
        const inside =
          !/\slabelPlacement="outside"/.test(tag) ||
          /\s(placeholder|description)=/.test(tag);
        if (inside !== Boolean(match[1])) {
          const line = src.slice(0, match.index!).split("\n").length;
          wrong.push(`${path.relative(SRC, file)}:${line}`);
        }
      }
    }
    expect(seen).toBeGreaterThan(0);
    expect(wrong).toEqual([]);
  });
});
