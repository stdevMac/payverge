"use client";

import { useCallback, useEffect } from "react";
import { useAccount, useChainId, useConnect, useSignMessage } from "wagmi";
import { publishWalletBridge, resetWalletBridge } from "./walletBridgeStore";

/**
 * Mirrors the wagmi account into the wallet bridge store so the root-level
 * HybridAuthProvider can drive wallet sign-in without importing wagmi.
 * Render inside WagmiProvider (DynamicProvider does this).
 *
 * While wagmi is (re)connecting after a mount, `isConnected` is false even
 * for a wallet that is about to come back. The bridge stays "unavailable"
 * through that window so the auth provider does not read it as a logout.
 */
export function WalletBridge(): null {
  const { address, isConnected, status } = useAccount();
  const chainId = useChainId();
  const { signMessageAsync } = useSignMessage();
  const { connectors, connectAsync } = useConnect();
  const connectWallet = useCallback(async () => {
    const connector =
      connectors.find((candidate) => candidate.name !== "Injected") ??
      connectors[0];
    const { accounts, chainId: connectedChainId } = await connectAsync({
      connector,
    });
    return { address: accounts[0], chainId: connectedChainId };
  }, [connectors, connectAsync]);
  const settling = status === "reconnecting" || status === "connecting";

  useEffect(() => {
    if (settling) {
      resetWalletBridge(connectWallet);
      return;
    }
    publishWalletBridge({
      address,
      isConnected,
      chainId,
      signMessageAsync,
      connectWallet,
    });
  }, [settling, address, isConnected, chainId, signMessageAsync, connectWallet]);

  useEffect(() => () => resetWalletBridge(), []);

  return null;
}
