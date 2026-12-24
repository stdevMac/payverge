/** @jest-environment jsdom */
import { act, renderHook, waitFor } from "@testing-library/react";

import { fakeLockManager, setVisibility } from "./printTestTabs";

import { getOrCreatePrintClientId, usePrintLeader } from "./usePrintLeader";

describe("usePrintLeader", () => {
  afterEach(() => {
    Object.defineProperty(globalThis.navigator, "locks", {
      configurable: true,
      value: undefined,
    });
  });

  it("becomes leader when the Web Lock is granted", async () => {
    const request = jest.fn(
      (_name: string, cb: (lock: unknown) => Promise<void>) => {
        void cb({});
        return new Promise(() => {});
      },
    );
    Object.defineProperty(globalThis.navigator, "locks", {
      configurable: true,
      value: { request },
    });
    const { result } = renderHook(() => usePrintLeader(42));
    await waitFor(() => expect(result.current.isLeader.current).toBe(true));
    expect(request).toHaveBeenCalledWith(
      "payverge-print-leader-42",
      expect.any(Function),
    );
  });

  it("falls back when Web Locks is unavailable", async () => {
    Object.defineProperty(globalThis.navigator, "locks", {
      configurable: true,
      value: undefined,
    });
    // Mock BroadcastChannel for the fallback path.
    const postMessage = jest.fn();
    (globalThis as any).BroadcastChannel = class {
      onmessage: ((ev: MessageEvent) => void) | null = null;
      postMessage = postMessage;
      close = jest.fn();
    };
    const { result } = renderHook(() => usePrintLeader(7));
    await waitFor(() => expect(result.current.isLeader.current).toBe(true));
  });

  it("releases leadership on unmount", async () => {
    const request = jest.fn(
      (_name: string, cb: (lock: unknown) => Promise<void>) => {
        void cb({});
        return new Promise(() => {});
      },
    );
    Object.defineProperty(globalThis.navigator, "locks", {
      configurable: true,
      value: { request },
    });
    const { result, unmount } = renderHook(() => usePrintLeader(42));
    await waitFor(() => expect(result.current.isLeader.current).toBe(true));
    unmount();
    expect(result.current.isLeader.current).toBe(false);
  });
});

describe("usePrintLeader across tabs", () => {
  const leads = (tab: {
    result: { current: ReturnType<typeof usePrintLeader> };
  }) => tab.result.current.isLeader.current;

  afterEach(() => {
    act(() => setVisibility("visible"));
    jest.useRealTimers();
    Object.defineProperty(globalThis.navigator, "locks", {
      configurable: true,
      value: undefined,
    });
  });

  it("follows the tab staff are looking at", async () => {
    Object.defineProperty(globalThis.navigator, "locks", {
      configurable: true,
      value: fakeLockManager(),
    });
    const onAcquire = jest.fn();
    const first = renderHook(() => usePrintLeader(42));
    await waitFor(() => expect(leads(first)).toBe(true));

    act(() => setVisibility("hidden"));
    expect(leads(first)).toBe(false);
    setVisibility("visible", { silent: true });
    const second = renderHook(() => usePrintLeader(42, onAcquire));
    await waitFor(() => expect(leads(second)).toBe(true));
    expect(onAcquire).toHaveBeenCalledTimes(1);
    expect(leads(first)).toBe(false);

    second.unmount();
    act(() => setVisibility("visible"));
    await waitFor(() => expect(leads(first)).toBe(true));
  });

  it("hands over only once the ticket under way is out", async () => {
    Object.defineProperty(globalThis.navigator, "locks", {
      configurable: true,
      value: fakeLockManager(),
    });
    let busy = true;
    const tab = renderHook(() => usePrintLeader(42, undefined, () => busy));
    await waitFor(() => expect(leads(tab)).toBe(true));
    act(() => setVisibility("hidden"));
    expect(leads(tab)).toBe(true);
    act(() => tab.result.current.yieldIfHidden());
    expect(leads(tab)).toBe(true);
    busy = false;
    act(() => tab.result.current.yieldIfHidden());
    expect(leads(tab)).toBe(false);
  });

  it("does not lead from a lock it no longer waits for", async () => {
    const locks = fakeLockManager();
    Object.defineProperty(globalThis.navigator, "locks", {
      configurable: true,
      value: locks,
    });
    let releaseOther: () => void = () => {};
    void locks.request(
      "payverge-print-leader-42",
      () => new Promise<void>((resolve) => (releaseOther = resolve)),
    );
    const tab = renderHook(() => usePrintLeader(42));
    await act(async () => {});
    act(() => setVisibility("hidden"));
    await act(async () => releaseOther());
    expect(leads(tab)).toBe(false);
    // The lock was passed on, so coming back gets it.
    act(() => setVisibility("visible"));
    await waitFor(() => expect(leads(tab)).toBe(true));
  });

  it("follows visibility without Web Locks too", () => {
    jest.useFakeTimers();
    type Handler = ((ev: MessageEvent) => void) | null;
    const channels: { onmessage: Handler }[] = [];
    (globalThis as any).BroadcastChannel = class {
      onmessage: Handler = null;
      constructor() {
        channels.push(this);
      }
      postMessage(data: unknown) {
        channels
          .filter((other) => other !== this)
          .forEach((other) => other.onmessage?.({ data } as MessageEvent));
      }
      close() {
        channels.splice(channels.indexOf(this), 1);
      }
    };
    const first = renderHook(() => usePrintLeader(7));
    act(() => void jest.advanceTimersByTime(100));
    expect(leads(first)).toBe(true);
    act(() => setVisibility("hidden"));
    expect(leads(first)).toBe(false);
    act(() => void jest.advanceTimersByTime(10_000));
    expect(leads(first)).toBe(false);

    setVisibility("visible", { silent: true });
    const second = renderHook(() => usePrintLeader(7));
    act(() => void jest.advanceTimersByTime(100));
    expect(leads(second)).toBe(true);
    expect(leads(first)).toBe(false);
  });
});

describe("getOrCreatePrintClientId", () => {
  beforeEach(() => {
    window.localStorage.clear();
  });

  it("returns a stable UUID across calls", () => {
    const a = getOrCreatePrintClientId();
    const b = getOrCreatePrintClientId();
    expect(a).toBe(b);
    expect(a).toMatch(
      /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i,
    );
  });
});
