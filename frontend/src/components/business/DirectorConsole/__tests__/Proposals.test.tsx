/** @jest-environment jsdom */
/**
 * Phase 5 wiring: proposals arriving on the stream's response.complete render
 * as ProposalCards under the transcript; dismiss removes a card; sending a
 * new ask clears all staged cards (a fresh answer supersedes them).
 */
import React from "react";
import { render, screen, fireEvent, waitFor, act } from "@testing-library/react";

import type { UseDirectorStreamApi } from "@/hooks/useDirectorStream";

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }),
  getTranslation: (key: string) =>
    key === "directorConsole.quickPrompts" ? [] : key,
}));

jest.mock("@/hooks/useBusinessAccess", () => ({
  useBusinessAccess: () => ({
    hasAccess: true,
    isSuspended: false,
    aiConfigured: true,
    loading: false,
  }),
}));

// Stable instance: the dashboard's stream-complete effect lists `trackClick`
// in its deps, so a mock returning a fresh jest.fn() per render would re-fire
// the effect on every render and loop forever once `complete` is set.
jest.mock("@/hooks/useAnalytics", () => {
  const mockTrack = jest.fn();
  return { useClickTracking: () => mockTrack };
});

jest.mock("next/navigation", () => ({
  useRouter: () => ({ push: jest.fn() }),
}));

jest.mock("@/api/directorConsole", () => {
  const actual = jest.requireActual("@/api/directorConsole");
  return {
    ...actual,
    listDirectorThreads: jest.fn().mockResolvedValue({ threads: [] }),
    getDirectorThreadMessages: jest.fn().mockResolvedValue({ messages: [] }),
    submitDirectorFeedback: jest.fn().mockResolvedValue({}),
    applyDirectorAction: jest.fn(),
    undoDirectorAction: jest.fn(),
    listDirectorAppliedActions: jest.fn().mockResolvedValue({ actions: [] }),
  };
});

// Mock the stream hook: this spec exercises the dashboard's wiring of the
// `complete` payload, not SSE parsing (covered by useDirectorStream tests).
const mockStreamState: { api: UseDirectorStreamApi } = {
  api: {
    toolCalls: [],
    streaming: false,
    complete: null,
    error: null,
    aborted: false,
    start: jest.fn().mockResolvedValue(undefined),
    abort: jest.fn(),
    reset: jest.fn(),
  },
};

jest.mock("@/hooks/useDirectorStream", () => ({
  useDirectorStream: () => mockStreamState.api,
}));

// The Pre-Shift deck (mounted as the dashboard front door) pulls in the
// proactive-insights API + shared SSE EventSource, which jsdom lacks and these
// chat-behavior suites do not exercise. PreShift has its own dedicated tests
// (PreShift / PreShiftCard / insightCopy / preShiftI18n), so stub it here.
// The BriefingStrip (dashboard front door) pulls in the briefing API + shared
// SSE EventSource, which jsdom lacks and these chat-behavior suites do not
// exercise. BriefingStrip has its own dedicated tests, so stub it (and its
// drawer) here. (PreShift is no longer rendered by the dashboard.)
jest.mock("../BriefingStrip", () => ({ __esModule: true, default: () => null }));
jest.mock("../InsightsDrawer", () => ({ __esModule: true, default: () => null }));

import DirectorConsoleDashboard from "../DirectorConsoleDashboard";
import type { Business } from "@/api/business";
import {
  applyDirectorAction,
  getDirectorThreadMessages,
  listDirectorAppliedActions,
  listDirectorThreads,
  submitDirectorFeedback,
  undoDirectorAction,
} from "@/api/directorConsole";

const business = { id: 42, ai_settings: { ai_name: "Sage" } } as unknown as Business;

const proposal = {
  id: "pa_wire1",
  kind: "menu.adjust_prices" as const,
  title: "Raise dessert prices 5%",
  description: "",
  preview: { affected_count: 1, summary: "1 price changes", examples: [] },
  warnings: [],
  menu_version: 2,
  requires_reconfirm: false,
  expires_at: "2026-06-11T23:00:00Z",
};

function setComplete(rerender: (ui: React.ReactElement) => void) {
  mockStreamState.api = {
    ...mockStreamState.api,
    complete: {
      message_id: 1,
      thread_id: 9,
      proposed_actions: [proposal],
    },
  };
  rerender(<DirectorConsoleDashboard business={business} />);
}

describe("DirectorConsoleDashboard proposals wiring", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    mockStreamState.api = {
      ...mockStreamState.api,
      complete: null,
      streaming: false,
      start: jest.fn().mockResolvedValue(undefined),
      abort: jest.fn(),
      reset: jest.fn(),
    };
  });

  it("renders proposal cards from the stream complete payload and dismisses on click", async () => {
    const { rerender } = render(<DirectorConsoleDashboard business={business} />);
    expect(screen.queryByTestId("dc-proposal-card")).not.toBeInTheDocument();

    await act(async () => setComplete(rerender));

    expect(await screen.findByTestId("dc-proposals")).toBeInTheDocument();
    expect(screen.getByText("Raise dessert prices 5%")).toBeInTheDocument();
    expect(screen.getByTestId("dc-proposal-disclosure")).toBeInTheDocument();

    fireEvent.click(screen.getByTestId("dc-proposal-dismiss"));
    await waitFor(() => {
      expect(screen.queryByTestId("dc-proposal-card")).not.toBeInTheDocument();
    });
  });

  it("clears staged proposals when a new ask is sent", async () => {
    const { rerender } = render(<DirectorConsoleDashboard business={business} />);
    await act(async () => setComplete(rerender));
    expect(await screen.findByTestId("dc-proposals")).toBeInTheDocument();

    const textarea = screen.getByRole("textbox");
    fireEvent.change(textarea, { target: { value: "Another question" } });
    fireEvent.keyDown(textarea, { key: "Enter", metaKey: true });

    await waitFor(() => {
      expect(screen.queryByTestId("dc-proposals")).not.toBeInTheDocument();
    });
  });

  async function applyThenAskAgain(betweenSteps?: () => Promise<void>) {
    (applyDirectorAction as jest.Mock).mockResolvedValue({});
    (undoDirectorAction as jest.Mock).mockResolvedValue({});
    const { rerender } = render(<DirectorConsoleDashboard business={business} />);
    await act(async () => setComplete(rerender));
    await act(async () => {
      fireEvent.click(await screen.findByTestId("dc-proposal-apply"));
    });
    expect(await screen.findByTestId("dc-proposal-undo")).toBeInTheDocument();
    await betweenSteps?.();

    const textarea = screen.getByRole("textbox");
    fireEvent.change(textarea, { target: { value: "Another question" } });
    await act(async () => {
      fireEvent.keyDown(textarea, { key: "Enter", metaKey: true });
    });
    expect(screen.queryByTestId("dc-proposals")).not.toBeInTheDocument();

    mockStreamState.api = {
      ...mockStreamState.api,
      complete: { message_id: 2, thread_id: 9, proposed_actions: [] },
    };
    await act(async () => {
      rerender(<DirectorConsoleDashboard business={business} />);
    });
  }

  it("keeps Undo, not Apply, on an applied card after the next question", async () => {
    await applyThenAskAgain();
    expect(await screen.findByTestId("dc-proposal-undo")).toBeInTheDocument();
    expect(screen.queryByTestId("dc-proposal-apply")).not.toBeInTheDocument();
  });

  it("does not bring an undone card back as applied", async () => {
    await applyThenAskAgain(async () => {
      await act(async () => {
        fireEvent.click(screen.getByTestId("dc-proposal-undo"));
      });
    });
    expect(screen.queryByTestId("dc-proposal-card")).not.toBeInTheDocument();
  });

  it("refreshes an open applied-changes panel after apply and undo", async () => {
    (applyDirectorAction as jest.Mock).mockResolvedValue({});
    (undoDirectorAction as jest.Mock).mockResolvedValue({});
    const { rerender } = render(<DirectorConsoleDashboard business={business} />);
    await act(async () => setComplete(rerender));
    await act(async () => {
      fireEvent.click(await screen.findByTestId("dc-applied-toggle"));
    });
    expect(listDirectorAppliedActions).toHaveBeenCalledTimes(1);
    await act(async () => {
      fireEvent.click(screen.getByTestId("dc-proposal-apply"));
    });
    expect(listDirectorAppliedActions).toHaveBeenCalledTimes(2);
    await act(async () => {
      fireEvent.click(screen.getByTestId("dc-proposal-undo"));
    });
    expect(listDirectorAppliedActions).toHaveBeenCalledTimes(3);
  });
});

describe("switching conversations", () => {
  const listThreads = listDirectorThreads as jest.Mock;
  const getMessages = getDirectorThreadMessages as jest.Mock;
  const thread = (id: number, title: string) => ({
    id,
    title,
    pinned: false,
    created_at: "2026-06-11T10:00:00Z",
    updated_at: "2026-06-11T10:00:00Z",
  });
  const answer = (threadId: number, content: string, extra = {}) => ({
    id: threadId * 10,
    thread_id: threadId,
    business_id: 42,
    role: "assistant",
    locale: "en",
    content,
    created_at: "2026-06-11T10:00:00Z",
    ...extra,
  });

  beforeEach(() => {
    jest.clearAllMocks();
    mockStreamState.api = { ...mockStreamState.api, complete: null };
    listThreads.mockResolvedValue({
      threads: [thread(1, "Conversation A"), thread(2, "Conversation B")],
    });
  });
  afterEach(() => {
    listThreads.mockResolvedValue({ threads: [] });
    getMessages.mockReset().mockResolvedValue({ messages: [] });
  });

  const open = async (title: string) => {
    await act(async () => {
      const option = screen.getByRole("option", { name: title });
      fireEvent.change(option.closest("select")!, {
        target: { value: (option as HTMLOptionElement).value },
      });
    });
  };

  it("ignores a late reply for the conversation that was left", async () => {
    let finishA: (value: unknown) => void = () => {};
    getMessages.mockImplementation((_business: number, id: number) =>
      id === 1
        ? new Promise((resolve) => {
            finishA = resolve;
          })
        : Promise.resolve({ messages: [answer(2, "Answer of B")] }),
    );
    render(<DirectorConsoleDashboard business={business} />);
    await screen.findByRole("option", { name: "Conversation B" });
    await open("Conversation B");
    expect(await screen.findByText("Answer of B")).toBeInTheDocument();

    await act(async () => finishA({ messages: [answer(1, "Answer of A")] }));
    expect(screen.queryByText("Answer of A")).not.toBeInTheDocument();
    expect(screen.getByText("Answer of B")).toBeInTheDocument();
  });

  it("does not keep the old messages when the next conversation fails to load", async () => {
    jest.spyOn(console, "error").mockImplementation(() => {});
    getMessages.mockImplementation((_business: number, id: number) =>
      id === 1
        ? Promise.resolve({ messages: [answer(1, "Answer of A")] })
        : Promise.reject(new Error("offline")),
    );
    render(<DirectorConsoleDashboard business={business} />);
    expect(await screen.findByText("Answer of A")).toBeInTheDocument();
    await open("Conversation B");
    expect(screen.queryByText("Answer of A")).not.toBeInTheDocument();
    (console.error as jest.Mock).mockRestore();
  });

  it("shows the last of two quick votes", async () => {
    const votes: Array<() => void> = [];
    let saved: "up" | "down" | undefined;
    (submitDirectorFeedback as jest.Mock).mockImplementation(
      (_business: number, _message: number, vote: "up" | "down") =>
        new Promise((resolve) => {
          votes.push(() => {
            saved = vote;
            resolve({});
          });
        }),
    );
    getMessages.mockImplementation(() =>
      Promise.resolve({ messages: [answer(1, "Answer of A", { feedback_vote: saved })] }),
    );
    render(<DirectorConsoleDashboard business={business} />);
    await screen.findByText("Answer of A");
    const button = (vote: string) =>
      screen.getAllByRole("button", { name: new RegExp(`feedback.${vote}$`) })[0];
    fireEvent.click(button("helpful"));
    fireEvent.click(button("notHelpful"));
    await act(async () => votes[0]());
    await act(async () => votes[1]());
    await waitFor(() => expect(button("notHelpful")).toHaveClass("text-rose-600"));

    // A vote saved after the owner left does not load the old conversation.
    fireEvent.click(button("helpful"));
    await open("Conversation B");
    getMessages.mockClear();
    await act(async () => votes[2]());
    expect(getMessages).not.toHaveBeenCalled();
  });

  it("brings an open proposal back with its conversation, unless it was dismissed", async () => {
    getMessages.mockImplementation((_business: number, id: number) =>
      Promise.resolve({
        messages: [
          answer(id, `Answer ${id}`, id === 1 ? { proposed_actions: [proposal] } : {}),
        ],
      }),
    );
    render(<DirectorConsoleDashboard business={business} />);
    expect(await screen.findByTestId("dc-proposal-card")).toBeInTheDocument();

    await open("Conversation B");
    await screen.findByText("Answer 2");
    expect(screen.queryByTestId("dc-proposal-card")).not.toBeInTheDocument();

    await open("Conversation A");
    expect(await screen.findAllByTestId("dc-proposal-card")).toHaveLength(1);

    fireEvent.click(screen.getByTestId("dc-proposal-dismiss"));
    await open("Conversation B");
    await screen.findByText("Answer 2");
    await open("Conversation A");
    await screen.findByText("Answer 1");
    expect(screen.queryByTestId("dc-proposal-card")).not.toBeInTheDocument();
  });
});
