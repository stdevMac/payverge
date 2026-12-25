/** @jest-environment node */
/**
 * Draws real codes on a small software canvas and reads them back with the
 * decoder that the app's own scanner uses.
 */
import jsQR from "jsqr";
import QRCode from "qrcode";
import {
  clampQrLogoSize,
  drawQrCard,
  loadQrLogo,
  qrDataUrlWithLogo,
  resolveQrStyle,
  type QrStyle,
} from "../qrRender";

// The PNG codec that qrcode itself uses.
const { PNG } = require("pngjs");

// Decoding takes a while on a busy machine.
jest.setTimeout(60_000);

type Pixels = { width: number; height: number; data: Uint8Array };
type Rect = [number, number, number, number];

const rgb = (hex: string) =>
  [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));

class SoftCanvas implements Pixels {
  data = new Uint8Array();
  texts: string[] = [];
  fonts: string[] = [];
  images: Rect[] = [];
  fillStyle = "#000000";
  font = "";
  textAlign = "";
  private w = 0;
  private h = 0;
  get width() {
    return this.w;
  }
  set width(value: number) {
    this.w = Math.floor(value);
    this.data = new Uint8Array(this.w * this.h * 4);
  }
  get height() {
    return this.h;
  }
  set height(value: number) {
    this.h = Math.floor(value);
    this.data = new Uint8Array(this.w * this.h * 4);
  }
  getContext() {
    return this;
  }
  /** Calls `paint` with the offset of each pixel and its place in the rect. */
  private each(
    [x, y, w, h]: Rect,
    paint: (at: number, u: number, v: number) => void,
  ) {
    const right = Math.min(this.w, Math.round(x + w));
    const bottom = Math.min(this.h, Math.round(y + h));
    for (let py = Math.max(0, Math.round(y)); py < bottom; py++) {
      for (let px = Math.max(0, Math.round(x)); px < right; px++) {
        paint((py * this.w + px) * 4, (px + 0.5 - x) / w, (py + 0.5 - y) / h);
      }
    }
  }
  fillRect(...rect: Rect) {
    const [r, g, b] = rgb(this.fillStyle);
    const out = this.data;
    this.each(rect, (at) => {
      out[at] = r;
      out[at + 1] = g;
      out[at + 2] = b;
      out[at + 3] = 255;
    });
  }
  drawImage(image: { pixels: Pixels }, ...rect: Rect) {
    this.images.push(rect);
    const { width, height, data } = image.pixels;
    const out = this.data;
    this.each(rect, (at, u, v) => {
      const column = Math.max(0, Math.min(width - 1, Math.floor(u * width)));
      const row = Math.max(0, Math.min(height - 1, Math.floor(v * height)));
      const from = (row * width + column) * 4;
      out[at] = data[from];
      out[at + 1] = data[from + 1];
      out[at + 2] = data[from + 2];
      out[at + 3] = 255;
    });
  }
  fillText(text: string) {
    this.texts.push(text);
    this.fonts.push(this.font);
  }
  toDataURL() {
    const png = new PNG({ width: this.w, height: this.h });
    png.data = Buffer.from(this.data);
    return `data:image/png;base64,${PNG.sync.write(png).toString("base64")}`;
  }
}

const fromDataUrl = (url: string): Pixels =>
  PNG.sync.read(Buffer.from(url.split(",")[1], "base64"));

/** A logo as busy as a code: dark and light squares. */
const LOGO: Pixels = { width: 8, height: 8, data: new Uint8Array(256) };
for (let i = 0; i < 64; i++) {
  const value = (i + (i >> 3)) % 2 ? 20 : 235;
  LOGO.data.set([value, value, value, 255], i * 4);
}

class FakeImage {
  onload?: () => void;
  onerror?: () => void;
  pixels?: Pixels;
  set src(url: string) {
    if (url.includes("never")) return;
    if (url.startsWith("data:")) this.pixels = fromDataUrl(url);
    queueMicrotask(() => {
      if (url.includes("broken")) return this.onerror?.();
      this.pixels ??= LOGO;
      this.onload?.();
    });
  }
}

const style: QrStyle = {
  logoUrl: "/media/logo.png",
  foregroundColor: "#000000",
  backgroundColor: "#ffffff",
  logoSize: 20,
  showBusinessName: false,
  showTableName: false,
  textFont: "Georgia",
};

const read = ({ data, width, height }: Pixels) =>
  jsQR(new Uint8ClampedArray(data), width, height)?.data ?? null;

const card = {
  tableCode: "TBL4F7K2",
  businessName: "Casa Pepa",
  tableName: "Patio 5",
  poweredByText: "Powered by Payverge",
};

const draw = async (change: Partial<QrStyle>, size = 300) => {
  const canvas = new SoftCanvas();
  await drawQrCard(canvas as unknown as HTMLCanvasElement, {
    ...card,
    size,
    style: { ...style, ...change },
  });
  return canvas;
};

// The operator's own browser is somewhere else: codes hold the public address.
const setPublicUrl = (url: string) => {
  (globalThis as { window?: unknown }).window = {
    location: { origin: "http://owner-laptop:3000" },
    __PAYVERGE_ENV__: { PUBLIC_URL: url },
  };
};

const HOSTS = [
  "http://10.0.0.5",
  "https://casapepa.example",
  "https://pedidos.restaurante-la-buena-mesa.example.com",
];

beforeAll(() => {
  Object.assign(globalThis, {
    Image: FakeImage,
    document: { createElement: () => new SoftCanvas() },
  });
});
afterAll(() => {
  for (const key of ["Image", "document", "window"]) {
    delete (globalThis as Record<string, unknown>)[key];
  }
});
beforeEach(() => setPublicUrl(HOSTS[1]));

describe.each(HOSTS)("codes on %s", (host) => {
  beforeEach(() => setPublicUrl(host));

  // 30 is the most the old slider allowed; tables saved with it exist.
  it.each([240, 300, 512])("scan with any logo size at %i px", async (size) => {
    for (const logoSize of [10, 20, 30]) {
      const canvas = await draw({ logoSize }, size);
      expect(canvas.images).toHaveLength(2);
      expect(read(canvas)).toBe(`${host}/t/${card.tableCode}`);
    }
  });

  it("scan from the print sheet, with and without a logo", async () => {
    const logo = await loadQrLogo(style.logoUrl);
    for (const withLogo of [logo, null]) {
      const url = await qrDataUrlWithLogo(
        card.tableCode,
        { ...style, logoSize: 30 },
        withLogo,
        512,
      );
      expect(read(fromDataUrl(url))).toBe(`${host}/t/${card.tableCode}`);
    }
  });
});

it("the previous settings did not scan with a large logo", async () => {
  const code = fromDataUrl(
    await QRCode.toDataURL(`${HOSTS[1]}/t/${card.tableCode}`, {
      width: 300,
      margin: 2,
    }),
  );
  expect(read(code)).not.toBeNull();
  const canvas = new SoftCanvas();
  canvas.width = canvas.height = 300;
  canvas.drawImage({ pixels: code }, 0, 0, 300, 300);
  canvas.fillStyle = "#ffffff";
  canvas.fillRect(100, 100, 100, 100);
  canvas.drawImage({ pixels: LOGO }, 105, 105, 90, 90);
  expect(read(canvas)).toBeNull();
});

it("uses level H with a logo and always keeps a four module margin", async () => {
  const spy = jest.spyOn(QRCode, "toDataURL");
  await draw({});
  await draw({ logoUrl: "" });
  expect(spy.mock.calls.map((call) => call[1])).toEqual([
    expect.objectContaining({ margin: 4, errorCorrectionLevel: "H" }),
    expect.objectContaining({ margin: 4, errorCorrectionLevel: "M" }),
  ]);
  spy.mockRestore();
});

it("limits the logo, whatever size was saved", async () => {
  expect([1, 10, 15, 30, 90].map(clampQrLogoSize)).toEqual([10, 10, 15, 22, 22]);
  const [, logo] = (await draw({ logoSize: 90 })).images;
  expect(logo[2]).toBeCloseTo(66);
});

it("draws the chosen names, footer and font at the size of the file", async () => {
  const canvas = await draw({ showBusinessName: true, showTableName: true }, 600);
  expect(canvas.texts).toEqual(["Casa Pepa - Patio 5", "Powered by Payverge"]);
  expect(canvas.fonts).toEqual(["bold 32px Georgia", "600 26px Georgia"]);
});

it("falls back to a plain code when the logo does not load", async () => {
  expect((await draw({ logoUrl: "/broken.png" })).images).toHaveLength(1);
  jest.useFakeTimers();
  const waiting = loadQrLogo("/never.png");
  jest.advanceTimersByTime(10_000);
  jest.useRealTimers();
  await expect(waiting).resolves.toBeNull();
  await expect(loadQrLogo("")).resolves.toBeNull();
});

it("draws nothing after the preview has changed", async () => {
  const canvas = new SoftCanvas();
  const onCodeDrawn = jest.fn();
  await drawQrCard(
    canvas as unknown as HTMLCanvasElement,
    { ...card, size: 300, style },
    { isCancelled: () => true, onCodeDrawn },
  );
  expect(canvas.images).toHaveLength(0);
  expect(onCodeDrawn).not.toHaveBeenCalled();
});

it("takes the table's style, then the venue's", () => {
  const venue = {
    qr_logo_url: "/venue.png",
    qr_logo_size: 15,
    qr_show_table_name: true,
    qr_text_font: "Arial",
    qr_background_color: "#ffffee",
  };
  expect(resolveQrStyle({}, venue)).toEqual({
    logoUrl: "/venue.png",
    foregroundColor: "#000000",
    backgroundColor: "#ffffee",
    logoSize: 15,
    showBusinessName: false,
    showTableName: true,
    textFont: "Arial",
  });
  // A table that was styled without a logo keeps having none. Its name is on
  // the code whatever was saved: twelve codes without names cannot be told apart.
  expect(
    resolveQrStyle({ qr_logo_url: "", qr_show_table_name: false }, venue),
  ).toMatchObject({ logoUrl: "", showTableName: true });
});
