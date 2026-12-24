/** @jest-environment jsdom */
import { useLayoutEffect } from "react";
import { renderHook, act } from "@testing-library/react";
import { useModalOpenKey } from "./useModalOpenKey";

describe("useModalOpenKey (L3-13)", () => {
  it("starts at 0 and bumps each time isOpen becomes true", () => {
    const { result, rerender } = renderHook(
      ({ open }: { open: boolean }) => useModalOpenKey(open),
      { initialProps: { open: false } },
    );
    expect(result.current).toBe(0);

    act(() => {
      rerender({ open: true });
    });
    expect(result.current).toBe(1);

    act(() => {
      rerender({ open: false });
    });
    expect(result.current).toBe(1);

    act(() => {
      rerender({ open: true });
    });
    expect(result.current).toBe(2);
  });

  it("never changes the key of a modal that is already on screen", () => {
    // Remounting an open dialog makes react-aria hide the new copy from
    // screen readers, so the first committed open render must have the key.
    const committed: Array<{ open: boolean; key: number }> = [];
    const { rerender } = renderHook(
      ({ open }: { open: boolean }) => {
        const key = useModalOpenKey(open);
        useLayoutEffect(() => {
          committed.push({ open, key });
        });
      },
      { initialProps: { open: false } },
    );
    rerender({ open: true });
    rerender({ open: false });
    rerender({ open: true });

    const openKeys = committed.filter((c) => c.open).map((c) => c.key);
    expect(openKeys).toEqual([1, 2]);
  });

  it("keeps its key when the modal is mounted already open", () => {
    const keys: number[] = [];
    renderHook(() => {
      keys.push(useModalOpenKey(true));
    });
    expect(new Set(keys).size).toBe(1);
  });
});
