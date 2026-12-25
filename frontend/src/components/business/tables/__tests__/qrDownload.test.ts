import { qrFileName } from "../qrDownload";

it("names the file after the table and the restaurant", () => {
  expect(qrFileName("Mesa 2", "Cantina Ana")).toBe("Mesa 2 - Cantina Ana.png");
  expect(qrFileName("テーブル 1", "寿司")).toBe("テーブル 1 - 寿司.png");
});

it("drops what a file name cannot hold", () => {
  expect(qrFileName("Bar/Patio: 1?", '"Ana" <Co.>')).toBe("Bar Patio 1 - Ana Co.png");
  expect(qrFileName("..", "")).toBe("QR.png");
  expect(qrFileName("Mesa 1", "")).toBe("Mesa 1.png");
});
