/** @jest-environment jsdom */
import { act, renderHook, waitFor } from "@testing-library/react";
import { usePushSubscription } from "./usePushSubscription";
import { axiosInstance } from "@/api/index";

let mockVapidKey = "";
jest.mock("@/config/publicConfig", () => ({
  getPublicConfig: () => ({ vapidPublicKey: mockVapidKey }),
}));
jest.mock("@/api/index", () => ({ axiosInstance: { post: jest.fn() } }));

const unsubscribe = jest.fn().mockResolvedValue(true);
const pushManager = {
  getSubscription: jest.fn().mockResolvedValue(null),
  subscribe: jest.fn().mockResolvedValue({
    toJSON: () => ({ endpoint: "https://push.example", keys: {} }),
    unsubscribe,
  }),
};

beforeEach(() => {
  jest.clearAllMocks();
  Object.defineProperty(navigator, "serviceWorker", {
    configurable: true,
    value: {
      ready: Promise.resolve({ pushManager }),
      register: jest.fn().mockResolvedValue({ pushManager }),
    },
  });
  Object.defineProperty(window, "PushManager", {
    configurable: true,
    value: class {},
  });
});
afterEach(() => {
  Reflect.deleteProperty(navigator, "serviceWorker");
  Reflect.deleteProperty(window, "PushManager");
});

it("is unsupported when the server has no VAPID key", () => {
  mockVapidKey = "";
  const { result } = renderHook(() => usePushSubscription(42));
  expect(result.current.isSupported).toBe(false);
});

it("undoes the browser subscription when the server did not save it", async () => {
  mockVapidKey = "AAAA";
  (axiosInstance.post as jest.Mock).mockRejectedValue(new Error("offline"));
  const { result } = renderHook(() => usePushSubscription(42));
  await waitFor(() => expect(result.current.isSupported).toBe(true));
  await act(async () => {
    await expect(result.current.subscribe()).rejects.toThrow("offline");
  });
  expect(unsubscribe).toHaveBeenCalled();
  expect(result.current.isSubscribed).toBe(false);
});
