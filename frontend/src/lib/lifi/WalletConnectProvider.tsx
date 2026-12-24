"use client";

import React, {
  createContext,
  useContext,
  useState,
  useCallback,
  useEffect,
} from "react";
import {
  createConfig,
  http,
  WagmiProvider,
  injected,
  useAccount,
  useConnect,
  useDisconnect,
  useChainId,
} from "wagmi";
import { getConnection, getWalletClient, switchChain } from "wagmi/actions";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { errMessage } from "@/utils/apiError";
import type { WalletClient } from "viem";
import { executeRoute, Route, RouteExtended } from "@lifi/sdk";
import {
  setLiFiWalletClient,
  initializeLiFi,
  getLiFiClient,
  SETTLEMENT_CHAIN_ID,
} from "./config";
import {
  mainnet,
  polygon,
  arbitrum,
  optimism,
  base,
  baseSepolia,
  avalanche,
  bsc,
} from "@/config/chains";

interface PaymentProgress {
  status: "idle" | "executing" | "success" | "error";
  currentStep: number;
  totalSteps: number;
  txHash?: string;
  error?: string;
}

function settlementChainTxHash(route: RouteExtended): string {
  let settlementHash = "";
  let receivingHash = "";
  let fallbackHash = "";

  route.steps.forEach((step) => {
    // LI.FI v4: Execution.process → Execution.actions
    step.execution?.actions.forEach((action) => {
      if (!action.txHash) {
        return;
      }

      fallbackHash = action.txHash;
      if (action.type === "RECEIVING_CHAIN") {
        receivingHash = action.txHash;
      }
      if (action.chainId === SETTLEMENT_CHAIN_ID) {
        settlementHash = action.txHash;
      }
    });
  });

  return settlementHash || receivingHash || fallbackHash;
}

// Supported chains for cross-chain payments
const supportedChains = [
  mainnet,
  polygon,
  arbitrum,
  optimism,
  base,
  baseSepolia,
  avalanche,
  bsc,
] as const;

// Create a separate wagmi config for cross-chain payments (isolated from main app's Dynamic Labs)
const crossChainWagmiConfig = createConfig({
  chains: supportedChains,
  connectors: [
    injected({
      shimDisconnect: true,
    }),
  ],
  transports: {
    [mainnet.id]: http(),
    [polygon.id]: http(),
    [arbitrum.id]: http(),
    [optimism.id]: http(),
    [base.id]: http(),
    [baseSepolia.id]: http(),
    [avalanche.id]: http(),
    [bsc.id]: http(),
  },
});

// Create a separate query client for cross-chain payments
const crossChainQueryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 60_000,
      refetchOnWindowFocus: false,
    },
    // As in createAppQueryClient: never hold a mutation until reconnect.
    mutations: { networkMode: "always" },
  },
});

type WalletConnectError = "no_wallet" | "rejected" | "failed";

function classifyConnectError(error: unknown): WalletConnectError {
  const { name, code } = (error ?? {}) as { name?: string; code?: number };
  if (name === "ProviderNotFoundError" || name === "ConnectorNotFoundError") {
    return "no_wallet";
  }
  if (name === "UserRejectedRequestError" || code === 4001) return "rejected";
  return "failed";
}

// useChainId() is the config's chain: it stays on a listed chain while the
// wallet is on one the app does not know, and useWalletClient() then has no
// client at all. So ask the wallet itself, switch it, and take a client after.
async function walletClientOn(chainId: number): Promise<WalletClient> {
  const { connector } = getConnection(crossChainWagmiConfig);
  if ((await connector?.getChainId()) !== chainId) {
    await switchChain(crossChainWagmiConfig, {
      chainId: chainId as (typeof supportedChains)[number]["id"],
    });
  }
  // Throws unless the wallet really is on chainId.
  return getWalletClient(crossChainWagmiConfig, {
    chainId: chainId as (typeof supportedChains)[number]["id"],
  });
}

// Hands LI.FI the wallet on the chain the next step needs.
async function lifiWalletClientOn(chainId: number): Promise<WalletClient> {
  const client = await walletClientOn(chainId);
  setLiFiWalletClient(client, lifiWalletClientOn);
  return client;
}

// Context for cross-chain wallet state
interface CrossChainWalletContextType {
  address: `0x${string}` | undefined;
  isConnected: boolean;
  chainId: number | undefined;
  isConnecting: boolean;
  connectInjected: () => void;
  /** Why the last connection attempt failed; null while one is running. */
  connectError: WalletConnectError | null;
  connectWalletConnect: () => void;
  disconnect: () => void;
  /** The wallet on `chainId`, switching it first if needed. Rejects when the
   *  wallet does not end up on that chain. */
  walletClientOn: (chainId: number) => Promise<WalletClient>;
  hasWalletConnect: boolean;
  // Payment execution
  paymentProgress: PaymentProgress;
  executePayment: (
    route: Route,
    onSuccess?: (txHash: string, route: RouteExtended) => void,
    onError?: (error: string) => void,
  ) => Promise<void>;
  resetPayment: () => void;
}

const CrossChainWalletContext =
  createContext<CrossChainWalletContextType | null>(null);

// Initialize LI.FI SDK once
let lifiInitialized = false;

// Inner component that uses wagmi hooks and syncs with LI.FI SDK
function CrossChainWalletInner({ children }: { children: React.ReactNode }) {
  const { address, isConnected } = useAccount();
  const chainId = useChainId();
  const { connect, connectors, isPending } = useConnect();
  const [connectError, setConnectError] = useState<WalletConnectError | null>(
    null,
  );
  const { disconnect: wagmiDisconnect } = useDisconnect();

  useEffect(() => {
    if (!lifiInitialized) {
      initializeLiFi();
      lifiInitialized = true;
    }
  }, []);

  const connectInjected = useCallback(() => {
    const injectedConnector = connectors.find((c) => c.id === "injected");
    setConnectError(null);
    if (!injectedConnector) {
      setConnectError("no_wallet");
      return;
    }
    connect(
      { connector: injectedConnector },
      { onError: (error) => setConnectError(classifyConnectError(error)) },
    );
  }, [connectors, connect]);

  const connectWalletConnect = useCallback(() => {
    // WalletConnect intentionally disabled for faster and more stable builds.
  }, []);

  const disconnect = useCallback(() => {
    wagmiDisconnect();
    setLiFiWalletClient(undefined);
  }, [wagmiDisconnect]);

  const hasWalletConnect = connectors.some((c) => c.id === "walletConnect");

  // Payment execution state
  const [paymentProgress, setPaymentProgress] = useState<PaymentProgress>({
    status: "idle",
    currentStep: 0,
    totalSteps: 0,
  });

  const resetPayment = useCallback(() => {
    setPaymentProgress({
      status: "idle",
      currentStep: 0,
      totalSteps: 0,
    });
  }, []);

  const executePayment = useCallback(
    async (
      route: Route,
      onSuccess?: (txHash: string, executedRoute: RouteExtended) => void,
      onError?: (error: string) => void,
    ) => {
      if (!address) {
        const error = "Wallet not connected";
        setPaymentProgress({
          status: "error",
          currentStep: 0,
          totalSteps: 0,
          error,
        });
        onError?.(error);
        return;
      }

      setPaymentProgress({
        status: "executing",
        currentStep: 0,
        totalSteps: route.steps.length,
      });

      try {
        await lifiWalletClientOn(route.fromChainId);
        const executedRoute = await executeRoute(getLiFiClient(), route, {
          updateRouteHook: (updatedRoute) => {
            let currentStep = 0;
            let lastTxHash: string | undefined;

            updatedRoute.steps.forEach((step, index) => {
              if (step.execution) {
                currentStep = index + 1;
                const lastAction =
                  step.execution.actions[step.execution.actions.length - 1];
                if (lastAction?.txHash) {
                  lastTxHash = lastAction.txHash;
                }
              }
            });

            setPaymentProgress({
              status: "executing",
              currentStep,
              totalSteps: updatedRoute.steps.length,
              txHash: lastTxHash,
            });
          },
        });

        // Prefer the destination-chain settlement transaction. The backend
        // verifies the USDC transfer on Base, so sending a source-chain bridge
        // tx hash would make a successful LI.FI payment look unverified.
        const finalTxHash = settlementChainTxHash(executedRoute);

        setPaymentProgress({
          status: "success",
          currentStep: route.steps.length,
          totalSteps: route.steps.length,
          txHash: finalTxHash,
        });

        onSuccess?.(finalTxHash, executedRoute);
      } catch (err: unknown) {
        console.error("Payment execution failed:", err);
        const errorMessage = errMessage(err) || "Payment failed";
        setPaymentProgress({
          status: "error",
          currentStep: 0,
          totalSteps: 0,
          error: errorMessage,
        });
        onError?.(errorMessage);
      }
    },
    [address],
  );

  const value: CrossChainWalletContextType = {
    address,
    isConnected,
    chainId,
    isConnecting: isPending,
    connectInjected,
    connectError,
    connectWalletConnect,
    disconnect,
    walletClientOn,
    hasWalletConnect,
    paymentProgress,
    executePayment,
    resetPayment,
  };

  return (
    <CrossChainWalletContext.Provider value={value}>
      {children}
    </CrossChainWalletContext.Provider>
  );
}

// Provider component - wraps children with isolated wagmi provider
export function CrossChainWalletProvider({
  children,
}: {
  children: React.ReactNode;
}) {
  return (
    <WagmiProvider config={crossChainWagmiConfig}>
      <QueryClientProvider client={crossChainQueryClient}>
        <CrossChainWalletInner>{children}</CrossChainWalletInner>
      </QueryClientProvider>
    </WagmiProvider>
  );
}

// Hook to use cross-chain wallet
export function useCrossChainWallet() {
  const context = useContext(CrossChainWalletContext);
  if (!context) {
    throw new Error(
      "useCrossChainWallet must be used within CrossChainWalletProvider",
    );
  }
  return context;
}
