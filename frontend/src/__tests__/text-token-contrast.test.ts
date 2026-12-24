import fs from "fs";
import path from "path";

/** WCAG AA for the text colours the shared tokens produce, from compiled CSS. */
const FRONTEND = path.join(__dirname, "..", "..");
const WHITE = [255, 255, 255];
const CREAM = [250, 249, 246]; // #faf9f6, the page background
const TABLE_HEAD = [244, 244, 245]; // NextUI default-100

let css = "";

beforeAll(async () => {
  const postcss = require("postcss");
  const tailwindcss = require("tailwindcss");
  const mod = require("../../tailwind.config");
  const config = mod.default ?? mod;
  const result = await postcss([
    tailwindcss({
      ...config,
      content: [
        {
          raw: "text-ink-400 text-gray-400 text-warm-400 text-warm-300 bg-ink-900 text-default-400 text-default-500 text-foreground-400 text-foreground-500 text-danger bg-danger text-danger-600 text-primary text-primary-600 bg-rose-600 text-amber-700 text-emerald-700 text-green-700 text-rose-700 bg-rose-50 bg-default-300 text-success-700 bg-success text-warning-700 bg-warning",
          extension: "html",
        },
      ],
      corePlugins: { ...(config.corePlugins ?? {}), preflight: false },
    }),
  ]).process("@tailwind base; @tailwind utilities;", { from: undefined });
  css = result.css;
}, 60000);

function hslToRgb(h: number, s: number, l: number): number[] {
  const a = s * Math.min(l, 1 - l);
  return [0, 8, 4].map((n) => {
    const k = (n + h / 30) % 12;
    return 255 * (l - a * Math.max(-1, Math.min(k - 3, 9 - k, 1)));
  });
}

function color(cls: string): number[] {
  const rule = css.match(new RegExp(`\\.${cls}\\s*\\{([^}]*)\\}`))?.[1];
  if (!rule) throw new Error(`no rule for ${cls}`);
  const rgb = rule.match(/rgb\((\d+) (\d+) (\d+)/);
  if (rgb) return rgb.slice(1, 4).map(Number);
  const name = rule.match(/hsl\(var\((--[\w-]+)\)/)?.[1];
  // The first definition is the light theme, the only one that ships.
  const hsl = css.match(
    new RegExp(`${name}:\\s*([\\d.]+) ([\\d.]+)% ([\\d.]+)%`),
  );
  if (!hsl) throw new Error(`cannot resolve ${cls}: ${rule}`);
  return hslToRgb(+hsl[1], +hsl[2] / 100, +hsl[3] / 100);
}

function luminance(rgb: number[]): number {
  const [r, g, b] = rgb.map((v) => {
    const c = v / 255;
    return c <= 0.03928 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function ratio(a: number[], b: number[]): number {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

const over = (top: number[], alpha: number, base: number[]) =>
  top.map((v, i) => v * alpha + base[i] * (1 - alpha));

describe("shared text tokens meet 4.5:1", () => {
  it.each([
    "text-ink-400",
    "text-gray-400",
    "text-warm-400",
    "text-default-400",
    "text-default-500",
    "text-foreground-400",
    "text-foreground-500",
    "text-danger",
    "text-primary",
    "text-amber-700",
    "text-emerald-700",
    "text-green-700",
    "text-rose-700",
  ])("%s on white, cream and table headers", (cls) => {
    for (const bg of [WHITE, CREAM, TABLE_HEAD]) {
      expect(ratio(color(cls), bg)).toBeGreaterThanOrEqual(4.5);
    }
  });

  it.each([
    ["text-danger-600", "text-danger"],
    ["text-primary-600", "text-primary"],
  ])("%s on its own 20%% tint (flat buttons and chips)", (text, tint) => {
    expect(
      ratio(color(text), over(color(tint), 0.2, WHITE)),
    ).toBeGreaterThanOrEqual(4.5);
  });

  it.each([
    ["text-success-700", "bg-success"],
    ["text-warning-700", "bg-warning"],
  ])("%s on its 20%% tint, on any page background", (text, tint) => {
    for (const bg of [WHITE, CREAM, TABLE_HEAD]) {
      expect(
        ratio(color(text), over(color(tint), 0.2, bg)),
      ).toBeGreaterThanOrEqual(4.5);
    }
  });

  it("option descriptions stay readable on a hovered option", () => {
    expect(
      ratio(color("text-foreground-500"), color("bg-default-300")),
    ).toBeGreaterThanOrEqual(4.5);
  });

  it("the venue directory link reads at rest", () => {
    const source = fs.readFileSync(
      path.join(FRONTEND, "src/components/venue-directory/VenueDirectory.tsx"),
      "utf8",
    );
    const opacity = Number(source.match(/text-brand opacity-(\d+)/)?.[1]) / 100;
    expect(
      ratio(over(color("text-primary"), opacity, WHITE), WHITE),
    ).toBeGreaterThanOrEqual(4.5);
  });

  it.each(["bg-danger", "bg-rose-600"])("white on %s", (bg) => {
    expect(ratio(WHITE, color(bg))).toBeGreaterThanOrEqual(4.5);
  });

  it("uses a token in the dark footer that reads there", () => {
    const footer = fs.readFileSync(
      path.join(FRONTEND, "src/components/Footer.tsx"),
      "utf8",
    );
    expect(footer).not.toMatch(/text-warm-400/);
    expect(ratio(color("text-warm-300"), color("bg-ink-900"))).toBeGreaterThanOrEqual(4.5);
  });
});
