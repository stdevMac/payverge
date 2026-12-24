// Stub Base mainnet JSON-RPC endpoint for the e2e stack (.github/workflows/e2e.yml).
//
// The backend asks for the chain id once at boot; with an answer it accepts
// USDC and can sign quotes. Nothing else is answered, so no transfer can ever
// verify against this stub.
//
// Usage: node scripts/ci/stub-base-rpc.mjs [port]   (default: 8545)
import { createServer } from "node:http";

const BASE_MAINNET_CHAIN_ID = "0x2105"; // 8453

createServer((req, res) => {
  let body = "";
  req.on("data", (chunk) => (body += chunk));
  req.on("end", () => {
    let call = {};
    try {
      call = JSON.parse(body) ?? {};
    } catch {
      // Not JSON: answered as an unsupported method below.
    }
    const answer =
      call.method === "eth_chainId"
        ? { result: BASE_MAINNET_CHAIN_ID }
        : { error: { code: -32601, message: "not supported by the CI stub" } };
    res.setHeader("Content-Type", "application/json");
    res.end(JSON.stringify({ jsonrpc: "2.0", id: call.id ?? null, ...answer }));
  });
}).listen(Number(process.argv[2] ?? 8545));
