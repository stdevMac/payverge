/**
 * @jest-environment jsdom
 */
import { act, render, screen } from "@testing-library/react";
import { AxiosError, type InternalAxiosRequestConfig } from "axios";
import toast, { Toaster } from "react-hot-toast";
import { OfflineToastGuard } from "@/components/ui/OfflineToastGuard";
import { createAppQueryClient } from "@/lib/createAppQueryClient";
import {
  guestOrderErrorInfo,
  presentGuestOrderError,
} from "@/lib/guestOrderErrors";
import { onlineManager } from "@tanstack/react-query";
import { axiosInstance } from "../instance";

const EN = "You're offline. Nothing was saved. Try again when you're back online.";

let online = true;
let sent: string[] = [];

beforeEach(() => {
  online = true;
  sent = [];
  localStorage.clear();
  document.documentElement.lang = "en";
  Object.defineProperty(navigator, "onLine", {
    configurable: true,
    get: () => online,
  });
  axiosInstance.defaults.baseURL = "http://stub.test/api/v1";
  axiosInstance.defaults.adapter = async (config: InternalAxiosRequestConfig) => {
    if (!online) throw new AxiosError("Network Error", "ERR_NETWORK", config, {});
    sent.push(String(config.url));
    return { data: {}, status: 200, statusText: "OK", headers: {}, config };
  };
});

afterEach(() => {
  act(() => toast.remove());
});

const failure = (request: Promise<unknown>) =>
  request.then(
    () => null,
    (error: Error & { offline?: boolean }) => error,
  );

describe("a change made while offline", () => {
  it.each([
    ["en", EN],
    ["es-AR", "Sin conexión. No se guardó nada. Intentá de nuevo cuando vuelva la conexión."],
    ["fr", "Vous êtes hors ligne. Rien n'a été enregistré. Réessayez une fois reconnecté."],
    ["xx", EN],
  ])("fails at once with the message in %s", async (lang, message) => {
    document.documentElement.lang = lang;
    online = false;
    const error = await failure(axiosInstance.post("/inside/bills/5/items", { a: 1 }));
    expect(error).toMatchObject({ offline: true, message });
  });

  it.each(["post", "put", "patch"] as const)(
    "stores nothing and sends nothing after reconnecting (%s)",
    async (method) => {
      online = false;
      const file = new FormData();
      file.append("file", new Blob(["x"]), "menu.png");
      expect(await failure(axiosInstance[method]("/inside/x", { a: 1 }))).not.toBeNull();
      expect(await failure(axiosInstance[method]("/inside/upload", file))).not.toBeNull();
      expect(localStorage).toHaveLength(0);

      online = true;
      await act(async () => {
        window.dispatchEvent(new Event("online"));
        await new Promise((resolve) => setTimeout(resolve, 20));
      });
      expect(sent).toEqual([]);
    },
  );

  it("does not claim that nothing was saved when the connection drops mid-request", async () => {
    axiosInstance.defaults.adapter = async (config: InternalAxiosRequestConfig) => {
      online = false;
      throw new AxiosError("Network Error", "ERR_NETWORK", config, {});
    };
    const error = await failure(axiosInstance.post("/inside/bills/5/items", {}));
    expect(error).not.toBeNull();
    expect(error?.offline).toBeUndefined();
    expect(error?.message).not.toBe(EN);
  });

  it("shows one message, not the caller's generic error on top", async () => {
    render(
      <>
        <Toaster />
        <OfflineToastGuard />
      </>,
    );
    online = false;
    await act(async () => {
      await axiosInstance.post("/inside/bills", {}).catch(() => {
        toast.error("Could not create the bill");
      });
    });
    expect(screen.getAllByText(EN)).toHaveLength(1);
    expect(screen.queryByText("Could not create the bill")).toBeNull();
  });

  it("tells a guest the order was not placed, instead of asking staff whether it was", async () => {
    online = false;
    const error = await failure(axiosInstance.post("/guest/table/T1/order", {}));
    expect(
      presentGuestOrderError(guestOrderErrorInfo(error), {
        path: "create-bill",
        orderRequestSent: true,
      }),
    ).toMatchObject({ messageKey: "menu.orderErrorGeneric", maybePlaced: false });
  });

  it("is not held back by React Query and sent on reconnect", async () => {
    onlineManager.setOnline(false);
    try {
      online = false;
      const client = createAppQueryClient();
      const mutation = client.getMutationCache().build(client, {
        ...client.getDefaultOptions().mutations,
        mutationFn: () => axiosInstance.post("/inside/shifts", {}),
      });
      const result = await Promise.race([
        failure(mutation.execute(undefined)),
        new Promise((resolve) => setTimeout(() => resolve("held"), 100)),
      ]);
      expect(result).toMatchObject({ offline: true });
      online = true;
      await act(async () => onlineManager.setOnline(true));
      expect(sent).toEqual([]);
    } finally {
      onlineManager.setOnline(true);
    }
  });
});
