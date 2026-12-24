/** @jest-environment jsdom */
import { act, renderHook, waitFor } from "@testing-library/react";
import { useBackToClose } from "../useBackToClose";

const settle = () =>
  act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 30));
  });

const open = (onBack = jest.fn()) =>
  renderHook(({ isOpen }) => useBackToClose(isOpen, onBack), {
    initialProps: { isOpen: true },
  });

describe("useBackToClose", () => {
  let back: jest.SpyInstance;
  beforeEach(() => {
    window.history.pushState({ page: true }, "", "/dashboard?tab=menu");
    back = jest.spyOn(window.history, "back");
  });
  afterEach(() => back.mockRestore());

  it("removes its entry on close", async () => {
    const { rerender } = open();
    rerender({ isOpen: false });
    await waitFor(() => expect(window.history.state).toEqual({ page: true }));
    expect(back).toHaveBeenCalledTimes(1);
  });

  it("removes it also after a refresh rewrote the entry's state", async () => {
    const { rerender } = open();
    // What router.refresh() does: same address, state of its own.
    window.history.replaceState({ fresh: true }, "");
    rerender({ isOpen: false });
    await waitFor(() => expect(window.history.state).toEqual({ page: true }));
    expect(back).toHaveBeenCalledTimes(1);
  });

  it("does not undo a move to another address", async () => {
    const { rerender } = open();
    window.history.replaceState({}, "", "/dashboard?tab=tables");
    rerender({ isOpen: false });
    await settle();
    expect(back).not.toHaveBeenCalled();
    expect(window.location.search).toBe("?tab=tables");
  });

  it("does not step back over a page opened from the dialog", async () => {
    const { rerender } = open();
    window.history.pushState({ next: true }, "");
    rerender({ isOpen: false });
    await settle();
    expect(back).not.toHaveBeenCalled();
  });

  it("gives a Back press to the dialog and stays on the page", async () => {
    const onBack = jest.fn();
    const { rerender } = open(onBack);
    window.history.back();
    await waitFor(() => expect(onBack).toHaveBeenCalledTimes(1));
    rerender({ isOpen: false });
    await waitFor(() => expect(window.history.state).toEqual({ page: true }));
  });
});
