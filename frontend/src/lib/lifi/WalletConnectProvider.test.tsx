/** @jest-environment jsdom */
import React from "react";
import { act, render, screen, waitFor } from "@testing-library/react";

jest.mock("@lifi/sdk", () => ({ executeRoute: jest.fn() }));
jest.mock("./config", () => ({
  setLiFiWalletClient: jest.fn(),
  initializeLiFi: jest.fn(),
  getLiFiClient: jest.fn(),
  SETTLEMENT_CHAIN_ID: 8453,
}));

import {
  CrossChainWalletProvider,
  useCrossChainWallet,
} from "./WalletConnectProvider";

const LINEA = 59144; // not one of the configured chains
const ADDRESS = "0x1111111111111111111111111111111111111111";

/** A browser wallet that sits on a chain the app does not list. */
function installWallet({ refuseSwitch }: { refuseSwitch: boolean }) {
  let chainId = LINEA;
  const listeners: Record<string, ((value: unknown) => void)[]> = {};
  const provider = {
    on: (event: string, fn: (value: unknown) => void) => {
      (listeners[event] ??= []).push(fn);
    },
    removeListener: (event: string, fn: (value: unknown) => void) => {
      listeners[event] = (listeners[event] ?? []).filter((l) => l !== fn);
    },
    request: jest.fn(
      async ({ method, params }: { method: string; params?: unknown[] }) => {
        switch (method) {
          case "eth_requestAccounts":
          case "eth_accounts":
            return [ADDRESS];
          case "eth_chainId":
            return `0x${chainId.toString(16)}`;
          case "wallet_switchEthereumChain": {
            if (refuseSwitch) {
              throw Object.assign(new Error("User rejected"), { code: 4001 });
            }
            const [{ chainId: hex }] = params as [{ chainId: string }];
            chainId = Number(hex);
            listeners.chainChanged?.forEach((fn) => fn(hex));
            return null;
          }
          default:
            return null;
        }
      },
    ),
  };
  Object.assign(window, { ethereum: provider });
  return provider;
}

let wallet: ReturnType<typeof useCrossChainWallet>;
function Probe() {
  wallet = useCrossChainWallet();
  return <p>{wallet.isConnected ? "connected" : "disconnected"}</p>;
}

async function connect() {
  render(
    <CrossChainWalletProvider>
      <Probe />
    </CrossChainWalletProvider>,
  );
  if (!wallet.isConnected) await act(async () => wallet.connectInjected());
  await waitFor(() => expect(screen.getByText("connected")).toBeInTheDocument());
}

describe("walletClientOn", () => {
  afterEach(async () => {
    await act(async () => wallet.disconnect());
  });

  it("switches a wallet that is on an unlisted network and returns its client", async () => {
    const provider = installWallet({ refuseSwitch: false });
    await connect();
    // The config never follows the wallet to a chain it does not know.
    expect(wallet.chainId).not.toBe(LINEA);

    let client: Awaited<ReturnType<typeof wallet.walletClientOn>>;
    await act(async () => {
      client = await wallet.walletClientOn(8453);
    });
    expect(client!.account?.address).toBe(ADDRESS);
    expect(await client!.getChainId()).toBe(8453);

    // Already there: no second prompt.
    await act(async () => {
      await wallet.walletClientOn(8453);
    });
    const switches = provider.request.mock.calls.filter(
      ([call]) => call.method === "wallet_switchEthereumChain",
    );
    expect(switches).toHaveLength(1);
  });

  it("rejects when the guest refuses the switch", async () => {
    installWallet({ refuseSwitch: true });
    await connect();
    await expect(wallet.walletClientOn(8453)).rejects.toThrow();
  });
});
