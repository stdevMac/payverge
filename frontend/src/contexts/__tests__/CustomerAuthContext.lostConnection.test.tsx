/** @jest-environment jsdom */
/** Runs the real API client: one lost request at page load must not sign a guest out. */
import React from "react";
import { render, screen, waitFor } from "@testing-library/react";
import { AxiosError, type InternalAxiosRequestConfig } from "axios";
import { CustomerAuthProvider, useCustomerAuth } from "../CustomerAuthContext";
import { axiosInstance } from "@/api/tools/instance";

jest.mock("@/utils/errorLogger", () => ({ logError: jest.fn() }));
jest.mock("@/utils/tokenRefresh", () => ({
  startTokenRefreshTimer: jest.fn(() => jest.fn()),
}));
jest.mock("@/lib/sentry/reporting", () => ({
  clearSentryIdentity: jest.fn(),
  setSentryIdentity: jest.fn(),
  captureClientError: jest.fn(),
}));

const BODIES: Record<string, unknown> = {
  "/customer/session-info": { authenticated: true, type: "customer" },
  "/customer/profile": { id: 42, email: "test@example.com", name: "Test" },
};

function Consumer() {
  const { customer, loading } = useCustomerAuth();
  return <p>{loading ? "loading" : (customer?.email ?? "signed out")}</p>;
}

function answer(failure: { url: string; status?: number }) {
  const calls: string[] = [];
  let failed = false;
  axiosInstance.defaults.adapter = async (config: InternalAxiosRequestConfig) => {
    const url = config.url ?? "";
    calls.push(url);
    if (url === failure.url && !failed) {
      failed = true;
      const response = failure.status
        ? { data: {}, status: failure.status, statusText: "", headers: {}, config }
        : undefined;
      throw new AxiosError("failed", "ERR_NETWORK", config, {}, response);
    }
    return { data: BODIES[url], status: 200, statusText: "OK", headers: {}, config };
  };
  return calls;
}

const originalAdapter = axiosInstance.defaults.adapter;
afterEach(() => {
  axiosInstance.defaults.adapter = originalAdapter;
});

it.each(["/customer/session-info", "/customer/profile"])(
  "keeps the guest signed in when %s is lost once",
  async (url) => {
    const calls = answer({ url });
    render(
      <CustomerAuthProvider>
        <Consumer />
      </CustomerAuthProvider>,
    );
    expect(
      await screen.findByText("test@example.com", undefined, { timeout: 5000 }),
    ).toBeInTheDocument();
    expect(calls.filter((call) => call === url)).toHaveLength(2);
  },
);

it("does not repeat a session request that was refused", async () => {
  const calls = answer({ url: "/customer/session-info", status: 401 });
  render(
    <CustomerAuthProvider>
      <Consumer />
    </CustomerAuthProvider>,
  );
  await waitFor(() => expect(screen.getByText("signed out")).toBeInTheDocument());
  expect(calls).toEqual(["/customer/session-info"]);
});
