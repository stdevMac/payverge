/** @jest-environment jsdom */
import { act, renderHook, waitFor } from "@testing-library/react";

import { axiosInstance } from "@/api/index";
import { usePushSubscription } from "@/hooks/usePushSubscription";

let mockVapidKey = "BEl62iUYgUivxIkv69yViEuiBIa";
jest.mock("@/config/publicConfig", () => ({
  getPublicConfig: () => ({ vapidPublicKey: mockVapidKey }),
}));
jest.mock("@/api/index", () => ({ axiosInstance: { get: jest.fn(), post: jest.fn() } }));

const post = axiosInstance.post as jest.Mock;
const get = axiosInstance.get as jest.Mock;
const getSubscription = jest.fn();
const browserUnsubscribe = jest.fn().mockResolvedValue(true);
const browserSubscribe = jest.fn();

beforeEach(() => {
  jest.clearAllMocks();
  mockVapidKey = "BEl62iUYgUivxIkv69yViEuiBIa";
  browserUnsubscribe.mockResolvedValue(true);
  getSubscription.mockResolvedValue(null);
  browserSubscribe.mockResolvedValue({
    toJSON: () => ({ endpoint: "https://push.example/1", keys: {} }),
    unsubscribe: browserUnsubscribe,
  });
  const registration = {
    pushManager: {
      getSubscription,
      subscribe: browserSubscribe,
    },
  };
  Object.defineProperty(navigator, "serviceWorker", {
    configurable: true,
    value: {
      ready: Promise.resolve(registration),
      register: jest.fn().mockResolvedValue(registration),
    },
  });
  Object.defineProperty(window, "PushManager", {
    configurable: true,
    value: class {},
  });
});

describe("usePushSubscription", () => {
  it("is unsupported when the install has no VAPID key", async () => {
    mockVapidKey = "";
    const { result } = renderHook(() => usePushSubscription(1));
    await act(async () => {});
    expect(result.current.isSupported).toBe(false);
  });

  it("drops the browser subscription and rejects when the server refuses it", async () => {
    post.mockRejectedValueOnce(new Error("500"));
    const { result } = renderHook(() => usePushSubscription(1));
    await waitFor(() => expect(result.current.isSupported).toBe(true));
    await act(async () => {
      await expect(result.current.subscribe()).rejects.toThrow("500");
    });
    expect(browserUnsubscribe).toHaveBeenCalledTimes(1);
    expect(result.current.isSubscribed).toBe(false);
    expect(result.current.isSubscribing).toBe(false);
  });

  describe("when the browser already has a subscription", () => {
    const order: string[] = [];
    const existing = {
      endpoint: "https://push.example/ana",
      unsubscribe: jest.fn(async () => {
        order.push("drop old");
        return true;
      }),
    };
    beforeEach(() => {
      order.length = 0;
      getSubscription.mockResolvedValue(existing);
    });

    it("counts as subscribed only when it is registered for this person", async () => {
      get.mockResolvedValue({ data: { subscriptions: [existing] } });
      const { result } = renderHook(() => usePushSubscription(1));
      await waitFor(() => expect(get).toHaveBeenCalled());
      await act(async () => {});
      expect(result.current.isSubscribed).toBe(true);
    });

    it("lets the next person subscribe with an endpoint of their own", async () => {
      get.mockResolvedValue({ data: { subscriptions: [] } });
      post.mockResolvedValue({});
      const { result } = renderHook(() => usePushSubscription(1));
      await waitFor(() => expect(get).toHaveBeenCalled());
      await act(async () => {});
      expect(result.current.isSubscribed).toBe(false);

      browserSubscribe.mockImplementationOnce(async () => {
        order.push("subscribe");
        return {
          toJSON: () => ({ endpoint: "https://push.example/ben", keys: {} }),
        };
      });
      await act(async () => result.current.subscribe());
      expect(order).toEqual(["drop old", "subscribe"]);
      expect(result.current.isSubscribed).toBe(true);
    });

    it("does not offer to subscribe again when the check fails", async () => {
      get.mockRejectedValue(new Error("offline"));
      const { result } = renderHook(() => usePushSubscription(1));
      await waitFor(() => expect(get).toHaveBeenCalled());
      await act(async () => {});
      expect(result.current.isSubscribed).toBe(true);
    });
  });

  it("registers the device once for a double click", async () => {
    post.mockResolvedValue({});
    const { result } = renderHook(() => usePushSubscription(1));
    await waitFor(() => expect(result.current.isSupported).toBe(true));
    await act(async () => {
      await Promise.all([
        result.current.subscribe(),
        result.current.subscribe(),
      ]);
    });
    expect(post).toHaveBeenCalledTimes(1);
    expect(result.current.isSubscribed).toBe(true);
  });
});
