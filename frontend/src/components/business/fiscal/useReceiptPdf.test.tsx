/** @jest-environment jsdom */
import { act, renderHook } from "@testing-library/react";
import toast from "react-hot-toast";
import { fiscalApi } from "@/api/fiscal";
import { useReceiptPdf } from "./useReceiptPdf";

jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { error: jest.fn(), success: jest.fn() },
}));
jest.mock("@/api/fiscal", () => ({
  fiscalApi: { getReceiptPdf: jest.fn() },
}));

const getPdf = fiscalApi.getReceiptPdf as jest.Mock;
const messages = { downloadFailed: "download failed", printFailed: "print failed" };
const row = { id: 9, receipt_number: "0001-9" };

const setPdfViewer = (enabled: boolean) =>
  Object.defineProperty(navigator, "pdfViewerEnabled", {
    configurable: true,
    value: enabled,
  });

describe("useReceiptPdf", () => {
  const createObjectURL = jest.fn(() => "blob:invoice");
  const revokeObjectURL = jest.fn();
  let click: jest.SpyInstance;

  beforeEach(() => {
    jest.clearAllMocks();
    Object.assign(URL, { createObjectURL, revokeObjectURL });
    setPdfViewer(true);
    getPdf.mockResolvedValue(new Blob(["%PDF"], { type: "application/pdf" }));
    click = jest
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(() => undefined);
  });

  afterEach(() => {
    click.mockRestore();
    document.querySelectorAll("iframe").forEach((frame) => frame.remove());
  });

  it("downloads through the authorised endpoint", async () => {
    const { result } = renderHook(() => useReceiptPdf("42", messages));
    await act(() => result.current.download(row));
    expect(getPdf).toHaveBeenCalledWith("42", 9);
    expect(click).toHaveBeenCalledTimes(1);
    expect(toast.error).not.toHaveBeenCalled();
  });

  it("prints only after the frame has loaded", async () => {
    const { result } = renderHook(() => useReceiptPdf("42", messages));
    let done: Promise<void> = Promise.resolve();
    await act(async () => {
      done = result.current.print(row);
      await Promise.resolve();
      await Promise.resolve();
    });
    const frame = document.querySelector("iframe")!;
    expect(frame.getAttribute("src")).toBe("blob:invoice");
    const print = jest.fn();
    Object.defineProperty(frame, "contentWindow", {
      value: { focus: jest.fn(), print },
    });
    expect(print).not.toHaveBeenCalled();
    await act(async () => {
      frame.dispatchEvent(new Event("load"));
      await done;
    });
    expect(print).toHaveBeenCalledTimes(1);
    // Removing the frame while the dialog is open would cancel the print.
    expect(document.querySelector("iframe")).not.toBeNull();
  });

  it("reports a failed download and a refused print", async () => {
    const { result } = renderHook(() => useReceiptPdf("42", messages));
    getPdf.mockRejectedValue(new Error("404"));
    await act(() => result.current.download(row));
    expect(toast.error).toHaveBeenLastCalledWith("download failed");
    await act(() => result.current.print(row));
    expect(toast.error).toHaveBeenLastCalledWith("print failed");
    expect(result.current.busy).toBe(false);
  });

  it("gives up instead of staying busy when the browser cannot show a PDF", async () => {
    const { result } = renderHook(() => useReceiptPdf("42", messages));
    setPdfViewer(false);
    await act(() => result.current.print(row));
    expect(toast.error).toHaveBeenLastCalledWith("print failed");

    setPdfViewer(true);
    jest.useFakeTimers();
    try {
      let done: Promise<void> = Promise.resolve();
      act(() => {
        done = result.current.print(row);
      });
      await act(async () => {
        await jest.advanceTimersByTimeAsync(15_000);
        await done;
      });
    } finally {
      jest.useRealTimers();
    }
    expect(toast.error).toHaveBeenCalledTimes(2);
    expect(result.current.busy).toBe(false);
    expect(document.querySelector("iframe")).toBeNull();
  });
});
