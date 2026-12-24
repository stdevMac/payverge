/** @jest-environment jsdom */
import { axiosInstance } from "@/api/tools/instance";
import { PUSH_DISMISSED_KEY } from "./releasePushSubscription";
import { clearStaffSession } from "./staffAuth";

jest.mock("@/api/tools/instance", () => ({
  axiosInstance: { post: jest.fn() },
}));
const post = axiosInstance.post as jest.Mock;
const unsubscribe = jest.fn();

function setServiceWorker(value: unknown) {
  Object.defineProperty(navigator, "serviceWorker", {
    configurable: true,
    value,
  });
}

beforeEach(() => {
  jest.clearAllMocks();
  post.mockResolvedValue({});
  setServiceWorker({
    getRegistration: async () => ({
      pushManager: { getSubscription: async () => ({ unsubscribe }) },
    }),
  });
});
afterEach(() => {
  jest.useRealTimers();
  Reflect.deleteProperty(navigator, "serviceWorker");
});

it("stops this device's push notices when staff sign out", async () => {
  unsubscribe.mockResolvedValue(true);
  await clearStaffSession();
  expect(unsubscribe).toHaveBeenCalledTimes(1);
  expect(post).toHaveBeenCalledWith("/staff/logout");
});

it("offers notifications again after a sign-out turned them off", async () => {
  localStorage.setItem(PUSH_DISMISSED_KEY, "7");
  await clearStaffSession();
  expect(localStorage.getItem(PUSH_DISMISSED_KEY)).toBeNull();
});

it("signs out when the browser refuses to unsubscribe", async () => {
  unsubscribe.mockRejectedValue(new Error("no"));
  await expect(clearStaffSession()).resolves.toBeUndefined();
  expect(post).toHaveBeenCalledWith("/staff/logout");
});

it("signs out when unsubscribing never finishes", async () => {
  jest.useFakeTimers();
  unsubscribe.mockReturnValue(new Promise(() => {}));
  const done = clearStaffSession();
  await jest.advanceTimersByTimeAsync(2000);
  await expect(done).resolves.toBeUndefined();
  expect(post).toHaveBeenCalledWith("/staff/logout");
});

it("signs out when no service worker is registered", async () => {
  setServiceWorker({ getRegistration: async () => undefined });
  await expect(clearStaffSession()).resolves.toBeUndefined();
});

it("forgets the assistant conversation of whoever signed out", async () => {
  sessionStorage.setItem("payverge_ops_session_7_staff:9", '{"threadId":1}');
  sessionStorage.setItem("payverge_director_handoff_7", '{"prompt":"x"}');
  await clearStaffSession();
  expect(sessionStorage).toHaveLength(0);
});
