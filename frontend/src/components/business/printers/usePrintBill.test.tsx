/**
 * @jest-environment jsdom
 */
import { act, renderHook } from "@testing-library/react";
import toast from "react-hot-toast";

import { createBillPrintJob } from "@/api/print";
import { usePrintBill } from "./usePrintBill";

const mockPrint = jest.fn();
jest.mock("./useIframePrint", () => ({ useIframePrint: () => ({ print: (html: string) => mockPrint(html) }) }));
jest.mock("@/api/print", () => ({ createBillPrintJob: jest.fn() }));
jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { success: jest.fn(), error: jest.fn() },
}));

const tString = (key: string) => (key === "print.failed" ? "failed: {message}" : key);
const run = async () => {
  const { result } = renderHook(() => usePrintBill(42, "es-ar", tString));
  await act(() => result.current(7));
};

beforeEach(() => jest.clearAllMocks());

it("prints here when the venue has no bill printer", async () => {
  (createBillPrintJob as jest.Mock).mockResolvedValue({ browser_html: "<p>ticket</p>" });
  await run();
  expect(createBillPrintJob).toHaveBeenCalledWith(42, 7, "es-ar");
  expect(mockPrint).toHaveBeenCalledTimes(1);
  expect(mockPrint).toHaveBeenCalledWith("<p>ticket</p>");
  expect(toast.success).not.toHaveBeenCalled();
  expect(toast.error).not.toHaveBeenCalled();
});

it.each(["<p>ticket</p>", null])(
  "leaves a queued bill to its station (payload %s)",
  async (payload_html) => {
    (createBillPrintJob as jest.Mock).mockResolvedValue({ id: 5, payload_html });
    await run();
    expect(mockPrint).not.toHaveBeenCalled();
    expect(toast.success).toHaveBeenCalledWith("print.queued");
  },
);

it("prints one copy when the button is pressed twice", async () => {
  (createBillPrintJob as jest.Mock).mockResolvedValue({ browser_html: "<p>ticket</p>" });
  const { result } = renderHook(() => usePrintBill(42, "en", tString));
  await act(() => Promise.all([result.current(7), result.current(7)]));
  expect(mockPrint).toHaveBeenCalledTimes(1);

  const later = Date.now() + 1100;
  const now = jest.spyOn(Date, "now").mockReturnValue(later);
  await act(() => result.current(7));
  expect(mockPrint).toHaveBeenCalledTimes(2);
  now.mockRestore();
});

it.each([{ browser_html: "<p>ticket</p>" }, { id: 5, payload_html: "<p>ticket</p>" }])(
  "ignores the second click of a double click after a fast print (%j)",
  async (answer) => {
    (createBillPrintJob as jest.Mock).mockResolvedValue(answer);
    const { result } = renderHook(() => usePrintBill(42, "en", tString));
    await act(() => result.current(7));
    await act(() => result.current(7));
    expect(createBillPrintJob).toHaveBeenCalledTimes(1);
    await act(() => result.current(8));
    expect(createBillPrintJob).toHaveBeenLastCalledWith(42, 8, "en");
  },
);

it("can be pressed again at once after an error", async () => {
  (createBillPrintJob as jest.Mock)
    .mockRejectedValueOnce(new Error("offline"))
    .mockResolvedValue({ browser_html: "<p>ticket</p>" });
  const { result } = renderHook(() => usePrintBill(42, "en", tString));
  await act(() => result.current(7));
  await act(() => result.current(7));
  expect(mockPrint).toHaveBeenCalledTimes(1);
});

it("says so when the ticket or the print fails", async () => {
  (createBillPrintJob as jest.Mock).mockRejectedValueOnce(new Error("offline"));
  await run();
  expect(toast.error).toHaveBeenLastCalledWith("failed: offline");

  (createBillPrintJob as jest.Mock).mockResolvedValue({ browser_html: "<p></p>" });
  mockPrint.mockRejectedValueOnce(new Error("no window"));
  await run();
  expect(toast.error).toHaveBeenLastCalledWith("failed: no window");
});
