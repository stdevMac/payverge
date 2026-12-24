/** @jest-environment jsdom */
import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";

jest.mock("react-hot-toast", () => { const e = jest.fn(); const s = jest.fn(); const f = Object.assign(jest.fn(), { error: e, success: s }); return { __esModule: true, default: f, toast: f }; });
jest.mock("@/i18n/SimpleTranslationProvider", () => ({ useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }), getTranslation: (key: string) => key }));
jest.mock("@/hooks/useBusinessAccess", () => ({ useBusinessAccess: () => ({ hasAccess: true, isSuspended: false, aiConfigured: true, loading: false }) }));
jest.mock("@/api/tools/instance", () => ({ axiosInstance: { get: jest.fn(), post: jest.fn(), put: jest.fn() } }));
// HybridAuthProvider transitively imports wagmi (ESM); stub useAuth to an
// owner principal (staffData: null) so the dashboard renders the full view.
jest.mock("@/providers/HybridAuthProvider", () => ({ useAuth: () => ({ staffData: null }) }));

import { axiosInstance } from "@/api/tools/instance";
import AiWaiterDashboard from "../AiWaiterDashboard";
import type { Business } from "@/api/business";

const mocked = axiosInstance as jest.Mocked<typeof axiosInstance>;
const business = { id: 1, ai_settings: { ai_name: "Sage", ai_enabled: true } } as unknown as Business;

const conversation = (id: number) => ({
  id, session_id: `s${id}`, table_code: `T${id}`, language: "en", status: "active",
  created_at: "", updated_at: "", message_count: 1, is_paused: false, cart_items_added: 0,
});
const message = (id: number, content: string) => ({
  data: [{ id, role: "user", content, created_at: "2026-12-24T10:00:00Z" }],
});

/** Requests for chat messages, answered by hand and in any order. */
let pending: Record<string, { resolve: (v: unknown) => void; reject: (e: unknown) => void }>;

async function openMonitor() {
  await act(async () => {
    render(<AiWaiterDashboard business={business} onUpdateBusiness={jest.fn()} />);
  });
  const { goToMonitorTab } = await import("./_goToMonitorTab");
  await goToMonitorTab();
  return screen.findAllByRole("button", { name: /monitor\.viewChat/ });
}

describe("AiWaiterDashboard transcript requests that answer late", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    pending = {};
    mocked.get.mockImplementation((url: string) => {
      const chat = /conversations\/(\d+)\/messages/.exec(url);
      if (chat) {
        return new Promise((resolve, reject) => {
          pending[chat[1]] = { resolve, reject };
        });
      }
      if (url.includes("/conversations?")) return Promise.resolve({ data: { conversations: [conversation(4), conversation(9)], total_pages: 1 } });
      if (url.includes("/insights")) return Promise.resolve({ data: { total_conversations: 2, total_messages: 2 } });
      if (url.includes("/whatsapp/status")) return Promise.resolve({ data: { status: "disconnected", enabled: false, built: false } });
      return Promise.resolve({ data: [] });
    });
  });

  it.each([
    ["answers", () => pending["4"].resolve(message(1, "question from table 4"))],
    ["fails", () => pending["4"].reject(new Error("boom"))],
  ])("keeps the open chat when the earlier one %s last", async (_name, settleFirst) => {
    const [first, second] = await openMonitor();
    fireEvent.click(first);
    fireEvent.keyDown(window, { key: "Escape" });
    fireEvent.click(second);
    await act(async () => {
      pending["9"].resolve(message(2, "question from table 9"));
    });
    expect(await screen.findByText("question from table 9")).toBeInTheDocument();

    await act(async () => settleFirst());
    expect(screen.getByText("question from table 9")).toBeInTheDocument();
    expect(screen.queryByText("question from table 4")).not.toBeInTheDocument();
    expect(screen.queryByText("aiWaiterDashboard.transcript.loadFailed")).not.toBeInTheDocument();
  });

  it("keeps loading, without the earlier chat's text, until the open chat answers", async () => {
    const [first, second] = await openMonitor();
    fireEvent.click(first);
    fireEvent.keyDown(window, { key: "Escape" });
    fireEvent.click(second);
    await act(async () => {
      pending["4"].resolve(message(1, "question from table 4"));
    });
    expect(screen.queryByText("question from table 4")).not.toBeInTheDocument();
    await act(async () => {
      pending["9"].resolve(message(2, "question from table 9"));
    });
    expect(await screen.findByText("question from table 9")).toBeInTheDocument();
  });
});
