/** @jest-environment jsdom */
import { act, renderHook, waitFor } from "@testing-library/react";

import { axiosInstance } from "@/api/index";
import { usePushSubscription } from "@/hooks/usePushSubscription";

let mockVapidKey = "BEl62iUYgUivxIkv69yViEuiBIa";
jest.mock("@/config/publicConfig", () => ({
  getPublicConfig: () => ({ vapidPublicKey: mockVapidKey }),
}));
jest.mock("@/api/index", () => ({ axiosInstance: { post: jest.fn() } }));

const post = axiosInstance.post as jest.Mock;
const browserUnsubscribe = jest.fn().mockResolvedValue(true);
const browserSubscribe = jest.fn();

beforeEach(() => {
  jest.clearAllMocks();
  mockVapidKey = "BEl62iUYgUivxIkv69yViEuiBIa";
  browserUnsubscribe.mockResolvedValue(true);
  browserSubscribe.mockResolvedValue({
    toJSON: () => ({ endpoint: "https://push.example/1", keys: {} }),
    unsubscribe: browserUnsubscribe,
  });
  const registration = {
    pushManager: {
      getSubscription: jest.fn().mockResolvedValue(null),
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
