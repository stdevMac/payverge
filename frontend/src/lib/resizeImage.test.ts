/** @jest-environment jsdom */
import { shrinkImage } from "./resizeImage";

const MB = 1024 * 1024;
const photo = (size: number, type = "image/jpeg", name = "IMG_1.jpg") => {
  const file = new File(["x"], name, { type });
  Object.defineProperty(file, "size", { value: size });
  return file;
};
const drawImage = jest.fn();
const close = jest.fn();
let blobs: (Blob | null)[];
let canvas: HTMLCanvasElement;

function setup(width: number, height: number, results: (Blob | null)[]) {
  blobs = results;
  global.createImageBitmap = jest.fn().mockResolvedValue({ width, height, close });
  jest.spyOn(HTMLCanvasElement.prototype, "getContext").mockImplementation(function (
    this: HTMLCanvasElement,
  ) {
    canvas = this;
    return { drawImage, fillRect: jest.fn() } as never;
  });
  jest
    .spyOn(HTMLCanvasElement.prototype, "toBlob")
    .mockImplementation((done) => done(blobs.shift() ?? null));
}

afterEach(() => {
  jest.restoreAllMocks();
  drawImage.mockClear();
  close.mockClear();
  // @ts-expect-error jsdom has none
  delete global.createImageBitmap;
});

it("shrinks a 9 MB phone photo to 2000 px and asks for it upright", async () => {
  setup(3024, 4032, [new Blob(["small"], { type: "image/jpeg" })]);
  const result = await shrinkImage(photo(9 * MB), 5 * MB);
  expect(createImageBitmap).toHaveBeenCalledWith(expect.anything(), {
    imageOrientation: "from-image",
  });
  expect([canvas.width, canvas.height]).toEqual([1500, 2000]);
  expect(result.size).toBe(5);
  expect(result.name).toBe("IMG_1.jpg");
  expect(close).toHaveBeenCalled();
});

it("leaves a photo alone that is already small", async () => {
  setup(1200, 800, []);
  const file = photo(MB);
  expect(await shrinkImage(file, 5 * MB)).toBe(file);
});

it("turns an iPhone HEIC into a JPEG at any size", async () => {
  setup(1200, 800, [new Blob(["jpeg"], { type: "image/jpeg" })]);
  const result = await shrinkImage(photo(MB, "image/heic", "IMG_2.HEIC"), 5 * MB);
  expect([result.type, result.name]).toEqual(["image/jpeg", "IMG_2.jpg"]);
});

it("falls back to JPEG when the browser's PNG is still too big", async () => {
  const big = new Blob(["x"], { type: "image/png" });
  Object.defineProperty(big, "size", { value: 8 * MB });
  setup(4000, 3000, [big, new Blob(["ok"], { type: "image/jpeg" })]);
  const result = await shrinkImage(photo(9 * MB, "image/png", "menu.png"), 5 * MB);
  expect([result.type, result.name]).toEqual(["image/jpeg", "menu.jpg"]);
});

it("reads the photo another way when createImageBitmap refuses it", async () => {
  setup(1, 1, [new Blob(["ok"], { type: "image/jpeg" })]);
  (createImageBitmap as jest.Mock).mockRejectedValue(new Error("no"));
  URL.createObjectURL = jest.fn(() => "blob:x");
  URL.revokeObjectURL = jest.fn();
  jest.spyOn(global, "Image").mockImplementation(() => {
    const image = { naturalWidth: 4000, naturalHeight: 2000, onload: () => {} };
    setTimeout(() => image.onload());
    return image as never;
  });
  await shrinkImage(photo(9 * MB), 5 * MB);
  expect([canvas.width, canvas.height]).toEqual([2000, 1000]);
  expect(URL.revokeObjectURL).toHaveBeenCalledWith("blob:x");
});

it("returns the original when the browser cannot read or write the picture", async () => {
  const file = photo(9 * MB);
  setup(4000, 3000, [null, null]);
  expect(await shrinkImage(file, 5 * MB)).toBe(file);
  jest.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(null);
  expect(await shrinkImage(file, 5 * MB)).toBe(file);
});

it.each(["image/gif", "application/pdf"])("does not touch %s", async (type) => {
  setup(4000, 3000, []);
  const file = photo(9 * MB, type, "a");
  expect(await shrinkImage(file, 5 * MB)).toBe(file);
  expect(createImageBitmap).not.toHaveBeenCalled();
});
