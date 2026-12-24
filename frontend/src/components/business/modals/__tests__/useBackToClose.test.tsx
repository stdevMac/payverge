/** @jest-environment jsdom */
import { act, renderHook, waitFor } from "@testing-library/react";
import { afterBackToClose, useBackToClose } from "../useBackToClose";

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

  it("removes its entry when the open bill was written to the address", async () => {
    const { rerender } = open();
    window.history.replaceState({}, "", "/dashboard?tab=menu&billId=5");
    rerender({ isOpen: false });
    await waitFor(() => expect(window.history.state).toEqual({ page: true }));
    expect(window.location.search).toBe("?tab=menu");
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

  describe("with one dialog on top of another", () => {
    const openTwo = () => {
      const backs = { below: jest.fn(), top: jest.fn() };
      const below = open(backs.below);
      const top = open(backs.top);
      return { backs, below, top };
    };

    it("gives Back only to the top one, then to the one below", async () => {
      const { backs, below, top } = openTwo();
      // Closing at once must not hand the same press to the dialog below.
      backs.top.mockImplementation(() => top.rerender({ isOpen: false }));
      window.history.back();
      await waitFor(() => expect(backs.top).toHaveBeenCalledTimes(1));
      await settle();
      expect(backs.below).not.toHaveBeenCalled();
      expect(window.location.search).toBe("?tab=menu");

      window.history.back();
      await waitFor(() => expect(backs.below).toHaveBeenCalledTimes(1));
      expect(backs.top).toHaveBeenCalledTimes(1);
      below.rerender({ isOpen: false });
      await waitFor(() => expect(window.history.state).toEqual({ page: true }));
    });

    it("keeps one entry for both and removes it with the last", async () => {
      const before = window.history.length;
      const { below, top } = openTwo();
      expect(window.history.length).toBe(before + 1);
      top.rerender({ isOpen: false });
      await settle();
      expect(back).not.toHaveBeenCalled();
      below.rerender({ isOpen: false });
      await waitFor(() => expect(window.history.state).toEqual({ page: true }));
      expect(back).toHaveBeenCalledTimes(1);
    });

    it("steps back once when both close together", async () => {
      const { below, top } = openTwo();
      below.rerender({ isOpen: false });
      top.rerender({ isOpen: false });
      await waitFor(() => expect(window.history.state).toEqual({ page: true }));
      await settle();
      expect(back).toHaveBeenCalledTimes(1);
    });
  });

  it("holds an address change until its entry is gone", async () => {
    const clear = jest.fn(() =>
      window.history.replaceState({ page: true }, "", "/dashboard?tab=bills"),
    );
    afterBackToClose(clear);
    expect(clear).toHaveBeenCalledTimes(1);

    const { rerender } = open();
    afterBackToClose(clear);
    rerender({ isOpen: false });
    expect(clear).toHaveBeenCalledTimes(1);
    await waitFor(() => expect(clear).toHaveBeenCalledTimes(2));
    await settle();
    expect(window.location.search).toBe("?tab=bills");
    expect(window.history.state).toEqual({ page: true });
  });
});
