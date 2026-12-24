/** @jest-environment jsdom */
import React from "react";
import {
  act,
  render,
  fireEvent,
  screen,
  waitFor,
  within,
} from "@testing-library/react";

import { getSetupStatus, completeOnboarding } from "@/api/onboarding";
import OnboardingHub from "./OnboardingHub";

const mockTrackOptionalActivationEvent = jest.fn((..._args: unknown[]) =>
  Promise.resolve("sent"),
);
jest.mock("@/lib/analytics/activationEvents", () => ({
  trackOptionalActivationEvent: (...args: unknown[]) =>
    mockTrackOptionalActivationEvent(...args),
  safeActivationToken: (
    value: string | null | undefined,
    fallback = "unknown",
  ) => value || fallback,
}));

jest.mock("@/api/onboarding", () => ({
  getSetupStatus: jest.fn(),
  completeOnboarding: jest.fn(),
}));

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));

const baseProps = {
  businessId: 42,
  businessName: "Trattoria Bella Vista",
  onboardingCompletedAt: null as string | null,
  refreshKey: 0,
  onNavigateToTab: jest.fn(),
};

beforeEach(() => {
  jest.clearAllMocks();
  localStorage.clear();
  sessionStorage.clear();
  (getSetupStatus as jest.Mock).mockReset();
  (completeOnboarding as jest.Mock).mockReset();
  (getSetupStatus as jest.Mock).mockReturnValue(new Promise(() => {})); // never resolves
  (completeOnboarding as jest.Mock).mockResolvedValue({
    completed_at: new Date().toISOString(),
  });
  mockTrackOptionalActivationEvent.mockClear();
});

it("renders an accessible skeleton while setup status is loading", () => {
  render(<OnboardingHub {...baseProps} />);
  const loading = screen.getByRole("status", {
    name: /setupProgress\.recovery\.loading/,
  });
  expect(loading).toHaveAttribute("aria-busy", "true");
});

const incompleteStatus = {
  steps: {
    business_profile: {
      done: true,
      has_name: true,
      has_address: true,
      has_currency: true,
    },
    tables: { done: false, count: 0 },
    menu: { done: false, categories: 0, items: 0 },
    staff: { done: false, count: 0 },
    payment: { done: false, count: 0 },
  },
  completed_count: 1,
  total_count: 5,
  required_done: false,
  all_done: false,
};

it("shows an accessible error and retry when the initial status request fails", async () => {
  (getSetupStatus as jest.Mock).mockRejectedValueOnce(new Error("offline"));
  render(<OnboardingHub {...baseProps} />);

  expect(await screen.findByRole("alert")).toHaveTextContent(
    /setupProgress\.recovery\.loadErrorTitle/,
  );
  expect(
    screen.getByRole("button", { name: /setupProgress\.recovery\.retry/ }),
  ).toBeInTheDocument();
});

it("restores the checklist when an initial status retry succeeds", async () => {
  (getSetupStatus as jest.Mock)
    .mockRejectedValueOnce(new Error("offline"))
    .mockResolvedValueOnce(incompleteStatus);
  render(<OnboardingHub {...baseProps} />);

  fireEvent.click(
    await screen.findByRole("button", {
      name: /setupProgress\.recovery\.retry/,
    }),
  );

  expect(
    await screen.findByText(/setupProgress\.incomplete\.stepsLeft/),
  ).toBeInTheDocument();
  expect(getSetupStatus).toHaveBeenCalledTimes(2);
});

it("keeps last-known progress visible when a refresh fails", async () => {
  (getSetupStatus as jest.Mock)
    .mockResolvedValueOnce(incompleteStatus)
    .mockRejectedValueOnce(new Error("offline"));
  const { rerender } = render(<OnboardingHub {...baseProps} refreshKey={0} />);
  await screen.findByText(/setupProgress\.incomplete\.stepsLeft/);

  rerender(<OnboardingHub {...baseProps} refreshKey={1} />);

  expect(
    await screen.findByText(/setupProgress\.recovery\.refreshError/),
  ).toBeInTheDocument();
  expect(
    screen.getByText(/setupProgress\.incomplete\.stepsLeft/),
  ).toBeInTheDocument();
});

it("retries with bounded backoff and offers support after repeated failure", async () => {
  jest.useFakeTimers();
  (getSetupStatus as jest.Mock).mockRejectedValue(new Error("offline"));

  try {
    render(<OnboardingHub {...baseProps} />);
    await act(async () => {
      await Promise.resolve();
    });
    expect(getSetupStatus).toHaveBeenCalledTimes(1);

    await act(async () => {
      jest.advanceTimersByTime(500);
      await Promise.resolve();
    });
    expect(getSetupStatus).toHaveBeenCalledTimes(2);

    await act(async () => {
      jest.advanceTimersByTime(1_000);
      await Promise.resolve();
    });
    expect(getSetupStatus).toHaveBeenCalledTimes(3);
    // No SUPPORT_EMAIL in the test env: the support link stays hidden
    // rather than pointing at the removed /contact page.
    expect(
      screen.queryByRole("link", { name: /setupProgress\.recovery\.support/ }),
    ).toBeNull();

    await act(async () => {
      jest.advanceTimersByTime(10_000);
      await Promise.resolve();
    });
    expect(getSetupStatus).toHaveBeenCalledTimes(3);
  } finally {
    jest.useRealTimers();
  }
});

it("hydrates the last-known-good checklist while a new request is pending", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(incompleteStatus);
  const first = render(<OnboardingHub {...baseProps} />);
  await screen.findByText(/setupProgress\.incomplete\.stepsLeft/);
  first.unmount();

  (getSetupStatus as jest.Mock).mockReset();
  (getSetupStatus as jest.Mock).mockReturnValue(new Promise(() => {}));
  render(<OnboardingHub {...baseProps} />);

  expect(
    screen.getByText(/setupProgress\.incomplete\.stepsLeft/),
  ).toBeInTheDocument();
});

it("keeps a hide preference after an error and successful recovery", async () => {
  localStorage.setItem(
    "payverge_hub_hidden_until_42",
    String(Date.now() + 60 * 60 * 1000),
  );
  (getSetupStatus as jest.Mock)
    .mockRejectedValueOnce(new Error("offline"))
    .mockResolvedValueOnce(incompleteStatus);
  const { container } = render(<OnboardingHub {...baseProps} />);

  fireEvent.click(
    await screen.findByRole("button", {
      name: /setupProgress\.recovery\.retry/,
    }),
  );
  await waitFor(() => expect(getSetupStatus).toHaveBeenCalledTimes(2));
  await waitFor(() => expect(container.firstChild).toBeNull());
});

it("lists only the required steps, with a spoken state, next step first", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(incompleteStatus);
  render(<OnboardingHub {...baseProps} />);
  const heading = await screen.findByText(
    /setupProgress\.incomplete\.stepsLeft_other/,
  );
  const guide = heading.closest("section")!;
  const [required, optional] = within(guide).getAllByRole("list");
  expect(
    within(required)
      .getAllByRole("listitem")
      .map((row) => row.textContent),
  ).toEqual([
    "businessDashboard.setupProgress.steps.menubusinessDashboard.setupProgress.states.todo",
    "businessDashboard.setupProgress.steps.tablesbusinessDashboard.setupProgress.states.todo",
    "businessDashboard.setupProgress.steps.business_profilebusinessDashboard.setupProgress.states.done",
  ]);
  expect(
    within(optional).getByText(/setupProgress\.steps\.payment/),
  ).toBeInTheDocument();
  expect(screen.getByText(/setupProgress\.optional\.title/)).toBeVisible();
});

it("the main button names the next step and opens it", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(incompleteStatus);
  render(<OnboardingHub {...baseProps} />);
  const main = await screen.findByTestId("setup-guide-next");
  expect(main).toHaveTextContent(/setupProgress\.steps\.menu/);
  fireEvent.click(main);
  // Same order as the backend's MissingRequiredSteps (menu first).
  expect(baseProps.onNavigateToTab).toHaveBeenCalledWith("menu");
});

it("tracks the visible next step and its click without using operator data", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(incompleteStatus);
  render(<OnboardingHub {...baseProps} />);

  await waitFor(() =>
    expect(mockTrackOptionalActivationEvent).toHaveBeenCalledWith(
      "onboarding_step_viewed",
      expect.objectContaining({
        locale: "en",
        onboarding_step: "menu",
      }),
    ),
  );

  fireEvent.click(screen.getByTestId("setup-guide-next"));
  expect(mockTrackOptionalActivationEvent).toHaveBeenCalledWith(
    "onboarding_step_clicked",
    expect.objectContaining({
      locale: "en",
      onboarding_step: "menu",
    }),
  );
  expect(mockTrackOptionalActivationEvent).not.toHaveBeenCalledWith(
    expect.anything(),
    expect.objectContaining({ businessName: expect.anything() }),
  );
});

it("navigates to a step's tab when its row is clicked", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(incompleteStatus);
  render(<OnboardingHub {...baseProps} />);
  fireEvent.click(
    await screen.findByRole("button", { name: /setupProgress\.steps\.tables/ }),
  );
  expect(baseProps.onNavigateToTab).toHaveBeenCalledWith("tables");
});

it("shows optional layout step only after tables exist and deep-links to Spaces", async () => {
  const withTablesNoLayout = {
    ...incompleteStatus,
    steps: {
      ...incompleteStatus.steps,
      tables: { done: true, count: 2 },
      layout: { done: false, count: 0 },
    },
    completed_count: 2,
  };
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(withTablesNoLayout);
  render(<OnboardingHub {...baseProps} />);
  const layoutChip = await screen.findByTestId("onboarding-layout-step");
  expect(layoutChip).toBeInTheDocument();
  fireEvent.click(layoutChip);
  expect(baseProps.onNavigateToTab).toHaveBeenCalledWith(
    "tables?tablesView=spaces",
  );
});

it("hides layout step when tables are not done yet", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(incompleteStatus);
  render(<OnboardingHub {...baseProps} />);
  await waitFor(() => screen.getByText(/setupProgress\.incomplete\.stepsLeft/));
  expect(screen.queryByTestId("onboarding-layout-step")).toBeNull();
});

async function openPaymentChooser(
  props: Partial<React.ComponentProps<typeof OnboardingHub>> = {},
  payment: Record<string, unknown> = {},
) {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce({
    ...incompleteStatus,
    steps: {
      ...incompleteStatus.steps,
      payment: { done: false, count: 0, ...payment },
    },
  });
  render(<OnboardingHub {...baseProps} {...props} />);
  const row = await screen.findByRole("button", {
    name: /setupProgress\.steps\.payment/,
  });
  expect(row).toHaveAttribute("aria-expanded", "false");
  fireEvent.click(row);
  expect(row).toHaveAttribute("aria-expanded", "true");
}
const chooser = (key: string) =>
  new RegExp(`setupProgress\\.paymentChooser\\.${key}$`);

it("the payment row opens the chooser in place, cash first", async () => {
  await openPaymentChooser({
    cardProviders: [
      { name: "paypal", label: "PayPal" },
      { name: "stripe", label: "Stripe" },
    ],
    country: "US",
  });
  expect(baseProps.onNavigateToTab).not.toHaveBeenCalled();
  const cash = screen.getByText(chooser("cashTitle"));
  const cards = screen.getByText(chooser("providerTitle"));
  expect(
    cash.compareDocumentPosition(cards) & Node.DOCUMENT_POSITION_FOLLOWING,
  ).toBeTruthy();

  fireEvent.click(screen.getByRole("button", { name: chooser("cashCta") }));
  expect(baseProps.onNavigateToTab).toHaveBeenCalledWith("bills");
  fireEvent.click(screen.getByRole("button", { name: chooser("providerCta") }));
  expect(baseProps.onNavigateToTab).toHaveBeenLastCalledWith(
    "plugins?plugin=stripe",
  );
  expect(screen.queryByText(chooser("moreOptions"))).toBeNull();
});

it("says so when the server offers no card provider", async () => {
  await openPaymentChooser({ cardProviders: [] });
  expect(screen.getByText(chooser("cardsOff"))).toBeInTheDocument();
  expect(
    screen.getByText(/setupProgress\.optional\.paymentHintCashOnly$/),
  ).toBeInTheDocument();
  expect(
    screen.queryByRole("button", { name: chooser("cardsCta") }),
  ).toBeNull();
});

it("does not claim cards are off while the catalog is unknown", async () => {
  await openPaymentChooser({ cardProviders: null });
  expect(screen.queryByText(chooser("cardsOff"))).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: chooser("cardsCta") }));
  expect(baseProps.onNavigateToTab).toHaveBeenLastCalledWith("plugins");
});

it.each([
  [false, "walletCta", "settings?section=payments"],
  [true, "walletEnableCta", "plugins?plugin=usdc_payment"],
])(
  "keeps USDC behind More options (wallet added: %s)",
  async (has_settlement_address, cta, target) => {
    await openPaymentChooser(
      { cardProviders: [], cryptoAvailable: true },
      { has_settlement_address },
    );
    expect(screen.queryByText(chooser("walletTitle"))).toBeNull();
    fireEvent.click(
      screen.getByRole("button", { name: chooser("moreOptions") }),
    );
    fireEvent.click(screen.getByRole("button", { name: chooser(cta) }));
    expect(baseProps.onNavigateToTab).toHaveBeenLastCalledWith(target);
  },
);

it("shows a pending staff invitation as sent", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce({
    ...incompleteStatus,
    pending_invites: 1,
    steps: { ...incompleteStatus.steps, staff: { done: true, count: 0 } },
  });
  render(<OnboardingHub {...baseProps} />);
  expect(
    await screen.findByText(/setupProgress\.optional\.inviteSent/),
  ).toBeInTheDocument();
});

it("a manager sees only the steps they may do and never completes setup", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(incompleteStatus);
  const { unmount } = render(
    <OnboardingHub {...baseProps} managerTabs={["overview", "tables"]} />,
  );
  expect(await screen.findByTestId("setup-guide-next")).toHaveTextContent(
    /steps\.tables/,
  );
  expect(screen.queryByText(/steps\.menu/)).toBeNull();
  expect(screen.queryByText(/steps\.payment/)).toBeNull();
  unmount();

  sessionStorage.clear();
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(doneStatus);
  const { container } = render(
    <OnboardingHub {...baseProps} managerTabs={["overview", "tables"]} />,
  );
  await waitFor(() => expect(getSetupStatus).toHaveBeenCalledTimes(2));
  await act(async () => {});
  expect(container.firstChild).toBeNull();
  expect(completeOnboarding).not.toHaveBeenCalled();
});

it("renders done chips as static (not buttons)", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(incompleteStatus);
  render(<OnboardingHub {...baseProps} />);
  await screen.findByText(/setupProgress\.steps\.business_profile/);
  expect(
    screen.queryByRole("button", {
      name: /setupProgress\.steps\.business_profile/,
    }),
  ).toBeNull();
});

it("renders null when hidden_until is in the future", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(incompleteStatus);
  localStorage.setItem(
    "payverge_hub_hidden_until_42",
    String(Date.now() + 60 * 60 * 1000),
  );
  const { container } = render(<OnboardingHub {...baseProps} />);
  await waitFor(() =>
    expect((getSetupStatus as jest.Mock).mock.calls.length).toBe(1),
  );
  // The status fetch resolving and the hub committing its hidden state are two
  // separate turns; wait for the commit instead of racing it.
  await waitFor(() => expect(container.firstChild).toBeNull());
});

it("renders State A when hidden_until has expired", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(incompleteStatus);
  localStorage.setItem(
    "payverge_hub_hidden_until_42",
    String(Date.now() - 60 * 60 * 1000),
  );
  render(<OnboardingHub {...baseProps} />);
  await screen.findByText(/setupProgress\.incomplete\.stepsLeft/);
});

it("writes hidden_until ≈ now+24h when Hide for today is clicked", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(incompleteStatus);
  const { container } = render(<OnboardingHub {...baseProps} />);
  const hideBtn = await screen.findByRole("button", {
    name: /setupProgress\.incomplete\.hideForToday/,
  });
  const before = Date.now();
  fireEvent.click(hideBtn);
  const written = Number(localStorage.getItem("payverge_hub_hidden_until_42"));
  expect(written).toBeGreaterThanOrEqual(before + 24 * 60 * 60 * 1000 - 5_000);
  expect(written).toBeLessThanOrEqual(before + 24 * 60 * 60 * 1000 + 5_000);
  await waitFor(() => expect(container.firstChild).toBeNull());
});

it("renders State A even when hidden if force_show flag is set", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(incompleteStatus);
  localStorage.setItem(
    "payverge_hub_hidden_until_42",
    String(Date.now() + 60 * 60 * 1000),
  );
  sessionStorage.setItem("payverge_hub_force_show_42", "1");
  render(<OnboardingHub {...baseProps} />);
  await screen.findByText(/setupProgress\.incomplete\.stepsLeft/);
});

it("consumes the force_show flag on mount so it is a one-shot override", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(incompleteStatus);
  sessionStorage.setItem("payverge_hub_force_show_42", "1");
  render(<OnboardingHub {...baseProps} />);
  await screen.findByText(/setupProgress\.incomplete\.stepsLeft/);
  expect(sessionStorage.getItem("payverge_hub_force_show_42")).toBeNull();
});

it("Hide for today hides the hub even when it was force-shown via Reopen setup", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(incompleteStatus);
  sessionStorage.setItem("payverge_hub_force_show_42", "1");
  const { container } = render(<OnboardingHub {...baseProps} />);
  const hideBtn = await screen.findByRole("button", {
    name: /setupProgress\.incomplete\.hideForToday/,
  });
  fireEvent.click(hideBtn);
  await waitFor(() => expect(container.firstChild).toBeNull());
});

it("ignores a corrupt (non-numeric) hidden_until and renders State A", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(incompleteStatus);
  localStorage.setItem("payverge_hub_hidden_until_42", "not-a-number");
  render(<OnboardingHub {...baseProps} />);
  await screen.findByText(/setupProgress\.incomplete\.stepsLeft/);
});

const doneStatus = {
  steps: {
    business_profile: {
      done: true,
      has_name: true,
      has_address: true,
      has_currency: true,
    },
    tables: { done: true, count: 4 },
    menu: { done: true, categories: 2, items: 12 },
    staff: { done: true, count: 3 },
    payment: { done: true, count: 1 },
  },
  completed_count: 5,
  total_count: 5,
  required_done: true,
  all_done: true,
};

it("renders State B celebration when all_done and completed_at is set within 24h", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(doneStatus);
  const fiveHoursAgo = new Date(Date.now() - 5 * 60 * 60 * 1000).toISOString();
  render(<OnboardingHub {...baseProps} onboardingCompletedAt={fiveHoursAgo} />);
  await screen.findByText(/setupProgress\.celebration\.title/);
  expect(
    screen.getByText(/setupProgress\.celebration\.subtitle/),
  ).toBeInTheDocument();
  expect(screen.getByTestId("setup-guide-next")).toHaveTextContent(
    /setupProgress\.celebration\.printCta/,
  );
  expect(completeOnboarding).not.toHaveBeenCalled();
});

it("fires completeOnboarding exactly once when all_done flips true with null completed_at", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(doneStatus);
  (completeOnboarding as jest.Mock).mockResolvedValueOnce({
    completed_at: new Date().toISOString(),
  });
  render(<OnboardingHub {...baseProps} />);
  await screen.findByText(/setupProgress\.celebration\.title/);
  await waitFor(() => expect(completeOnboarding).toHaveBeenCalledTimes(1));
  expect(completeOnboarding).toHaveBeenCalledWith(42);
});

it("retries a failed completion without issuing duplicate in-flight requests", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(doneStatus);
  let resolveRetry: ((value: { completed_at: string }) => void) | undefined;
  (completeOnboarding as jest.Mock)
    .mockRejectedValueOnce(new Error("network"))
    .mockImplementationOnce(
      () =>
        new Promise((resolve) => {
          resolveRetry = resolve;
        }),
    );
  const errSpy = jest.spyOn(console, "error").mockImplementation(() => {});

  render(<OnboardingHub {...baseProps} />);

  await waitFor(() => expect(completeOnboarding).toHaveBeenCalledTimes(1));
  const retry = await screen.findByRole("button", {
    name: /setupProgress\.recovery\.retryCompletion/,
  });
  fireEvent.click(retry);
  fireEvent.click(retry);
  expect(completeOnboarding).toHaveBeenCalledTimes(2);

  resolveRetry?.({ completed_at: new Date().toISOString() });
  expect(
    await screen.findByText(/setupProgress\.celebration\.title/),
  ).toBeInTheDocument();

  errSpy.mockRestore();
});

it("the first service starts with the QR sheet", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(doneStatus);
  const fiveHoursAgo = new Date(Date.now() - 5 * 60 * 60 * 1000).toISOString();
  render(<OnboardingHub {...baseProps} onboardingCompletedAt={fiveHoursAgo} />);
  fireEvent.click(await screen.findByTestId("setup-guide-next"));
  expect(baseProps.onNavigateToTab).toHaveBeenCalledWith("tables");
});

it("shows a preview-as-guest link on the celebration card when a first table code is available", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(doneStatus);
  const fiveHoursAgo = new Date(Date.now() - 5 * 60 * 60 * 1000).toISOString();
  render(
    <OnboardingHub
      {...baseProps}
      onboardingCompletedAt={fiveHoursAgo}
      firstTableCode="AI-T01"
    />,
  );
  await screen.findByText(/setupProgress\.celebration\.title/);
  const link = screen.getByRole("link", {
    name: /setupProgress\.celebration\.previewCta/,
  });
  expect(link).toHaveAttribute("href", "/t/AI-T01");
  expect(link).toHaveAttribute("target", "_blank");
  expect(link).toHaveAttribute("rel", expect.stringContaining("noopener"));
});

it("omits the preview-as-guest link when there is no table yet", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(doneStatus);
  const fiveHoursAgo = new Date(Date.now() - 5 * 60 * 60 * 1000).toISOString();
  render(<OnboardingHub {...baseProps} onboardingCompletedAt={fiveHoursAgo} />);
  await screen.findByText(/setupProgress\.celebration\.title/);
  expect(
    screen.queryByText(/setupProgress\.celebration\.previewCta/),
  ).not.toBeInTheDocument();
});

it("renders null when celebration window has elapsed (>24h)", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(doneStatus);
  const thirtyHoursAgo = new Date(
    Date.now() - 30 * 60 * 60 * 1000,
  ).toISOString();
  const { container } = render(
    <OnboardingHub {...baseProps} onboardingCompletedAt={thirtyHoursAgo} />,
  );
  await waitFor(() =>
    expect((getSetupStatus as jest.Mock).mock.calls.length).toBe(1),
  );
  // The status fetch resolving and the hub committing its hidden state are two
  // separate turns; wait for the commit instead of racing it.
  await waitFor(() => expect(container.firstChild).toBeNull());
  expect(completeOnboarding).not.toHaveBeenCalled();
});

// Required steps (profile + tables + menu) done, optional steps (staff,
// payment) skipped: the operator is "live" and should be celebrated.
const requiredDoneStatus = {
  steps: {
    business_profile: {
      done: true,
      has_name: true,
      has_address: true,
      has_currency: true,
    },
    tables: { done: true, count: 4 },
    menu: { done: true, categories: 2, items: 12 },
    staff: { done: false, count: 0 },
    payment: { done: false, count: 0 },
  },
  completed_count: 3,
  total_count: 5,
  required_done: true,
  all_done: false,
};

it("celebrates when required steps are done even if optional steps are skipped", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(requiredDoneStatus);
  const fiveHoursAgo = new Date(Date.now() - 5 * 60 * 60 * 1000).toISOString();
  render(<OnboardingHub {...baseProps} onboardingCompletedAt={fiveHoursAgo} />);
  await screen.findByText(/setupProgress\.celebration\.title/);
  expect(completeOnboarding).not.toHaveBeenCalled();
});

it("fires completeOnboarding when required_done flips true with null completed_at", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(requiredDoneStatus);
  (completeOnboarding as jest.Mock).mockResolvedValueOnce({
    completed_at: new Date().toISOString(),
  });
  render(<OnboardingHub {...baseProps} />);
  await screen.findByText(/setupProgress\.celebration\.title/);
  await waitFor(() => expect(completeOnboarding).toHaveBeenCalledTimes(1));
});

it("calls onViewChange with setup when rendering State A", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(incompleteStatus);
  const onViewChange = jest.fn();
  render(<OnboardingHub {...baseProps} onViewChange={onViewChange} />);
  await screen.findByText(/setupProgress\.incomplete\.stepsLeft/);
  expect(onViewChange).toHaveBeenLastCalledWith("setup");
});

it("calls onViewChange with hidden when rendering null (dormant)", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(doneStatus);
  const thirtyHoursAgo = new Date(
    Date.now() - 30 * 60 * 60 * 1000,
  ).toISOString();
  const onViewChange = jest.fn();
  render(
    <OnboardingHub
      {...baseProps}
      onboardingCompletedAt={thirtyHoursAgo}
      onViewChange={onViewChange}
    />,
  );
  await waitFor(() => expect(onViewChange).toHaveBeenLastCalledWith("hidden"));
});

it("calls onViewChange with service when rendering celebration", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(doneStatus);
  const fiveHoursAgo = new Date(Date.now() - 5 * 60 * 60 * 1000).toISOString();
  const onViewChange = jest.fn();
  render(
    <OnboardingHub
      {...baseProps}
      onboardingCompletedAt={fiveHoursAgo}
      onViewChange={onViewChange}
    />,
  );
  await screen.findByText(/setupProgress\.celebration\.title/);
  expect(onViewChange).toHaveBeenLastCalledWith("service");
});

it("re-fetches setup status when refreshKey changes", async () => {
  (getSetupStatus as jest.Mock)
    .mockResolvedValueOnce(incompleteStatus)
    .mockResolvedValueOnce({ ...incompleteStatus, completed_count: 3 });
  const { rerender } = render(<OnboardingHub {...baseProps} refreshKey={0} />);
  await waitFor(() =>
    expect((getSetupStatus as jest.Mock).mock.calls.length).toBe(1),
  );
  rerender(<OnboardingHub {...baseProps} refreshKey={1} />);
  await waitFor(() =>
    expect((getSetupStatus as jest.Mock).mock.calls.length).toBe(2),
  );
});

const completeStatus = {
  steps: {
    business_profile: {
      done: true,
      has_name: true,
      has_address: true,
      has_currency: true,
    },
    tables: { done: true, count: 3 },
    menu: { done: true, categories: 2, items: 10 },
    staff: { done: false, count: 0 },
    payment: { done: false, count: 0 },
  },
  completed_count: 3,
  total_count: 5,
  required_done: true,
  all_done: false,
};

it("celebration: print CTA sets the one-shot flag and navigates to Tables", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(completeStatus);
  render(
    <OnboardingHub
      {...baseProps}
      onboardingCompletedAt={new Date().toISOString()}
    />,
  );
  const printCta = await screen.findByRole("button", {
    name: /setupProgress\.celebration\.printCta/,
  });
  fireEvent.click(printCta);
  expect(window.sessionStorage.getItem("payverge_print_qr_on_open_42")).toBe(
    "1",
  );
  expect(baseProps.onNavigateToTab).toHaveBeenCalledWith("tables");
});

it("still asks for the codes when the sheet was opened but not printed", async () => {
  const notPrinted = {
    ...completeStatus,
    qr_previewed: false,
    has_first_order: false,
    has_first_paid_bill: false,
  };
  (getSetupStatus as jest.Mock)
    .mockResolvedValueOnce(notPrinted)
    .mockResolvedValueOnce(notPrinted);
  const props = {
    ...baseProps,
    onboardingCompletedAt: new Date().toISOString(),
  };
  const first = render(<OnboardingHub {...props} />);
  fireEvent.click(
    await screen.findByRole("button", {
      name: /setupProgress\.celebration\.printCta/,
    }),
  );
  first.unmount();
  render(<OnboardingHub {...props} />);
  expect(
    await screen.findByRole("button", {
      name: /setupProgress\.celebration\.printCta/,
    }),
  ).toBeInTheDocument();
});

it("walks through the first service: order, approve, take the payment", async () => {
  const step = async (
    flags: Record<string, unknown>,
    waiting: number | null = 0,
  ) => {
    sessionStorage.clear();
    (getSetupStatus as jest.Mock).mockResolvedValueOnce({
      ...completeStatus,
      qr_previewed: true,
      has_first_order: false,
      has_first_paid_bill: false,
      ...flags,
    });
    const view = render(
      <OnboardingHub
        {...baseProps}
        onboardingCompletedAt="2020-01-01T00:00:00Z"
        firstTableCode="T 1"
        ordersAwaitingApproval={waiting}
        firstPaymentAmount="$12.00"
      />,
    );
    await act(async () => {});
    return view;
  };

  // Not cut off after a day, and the QR codes were already seen.
  let view = await step({});
  expect(screen.getByTestId("setup-guide-next")).toHaveAttribute(
    "href",
    "/t/T%201",
  );
  view.unmount();

  view = await step({ has_first_order: true }, 1);
  fireEvent.click(screen.getByTestId("setup-guide-next"));
  expect(baseProps.onNavigateToTab).toHaveBeenLastCalledWith("kitchen");
  view.unmount();

  view = await step({ has_first_order: true }, 0);
  fireEvent.click(screen.getByTestId("setup-guide-next"));
  expect(baseProps.onNavigateToTab).toHaveBeenLastCalledWith("bills");
  view.unmount();

  view = await step({ has_first_order: true, has_first_paid_bill: true });
  expect(
    screen.getByText(/setupProgress\.paid\.titleAmount/),
  ).toBeInTheDocument();
  view.unmount();

  // Opened again days later, today's only bill is not the first payment.
  localStorage.setItem("payverge_hub_unpaid_day_42", "Mon Jan 06 2020");
  await step({ has_first_order: true, has_first_paid_bill: true });
  expect(screen.getByText(/setupProgress\.paid\.title$/)).toBeInTheDocument();
});

it("gives an unknown service step no Done or To do", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(completeStatus);
  render(
    <OnboardingHub
      {...baseProps}
      onboardingCompletedAt={new Date().toISOString()}
    />,
  );
  await screen.findByText(/setupProgress\.service\.title/);
  expect(screen.queryByText(/setupProgress\.states\./)).toBeNull();
});

it("shows the dashboard address with a copy button", async () => {
  const writeText = jest.fn().mockResolvedValue(undefined);
  Object.defineProperty(navigator, "clipboard", {
    configurable: true,
    value: { writeText },
  });
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(completeStatus);
  render(
    <OnboardingHub
      {...baseProps}
      onboardingCompletedAt={new Date().toISOString()}
      dashboardUrl="https://cafe.test/business/42/dashboard"
    />,
  );
  fireEvent.click(
    await screen.findByRole("button", {
      name: /setupProgress\.service\.copyAddress/,
    }),
  );
  expect(writeText).toHaveBeenCalledWith(
    "https://cafe.test/business/42/dashboard",
  );
  await waitFor(() =>
    expect(screen.getByRole("status")).toHaveTextContent(/service\.copied/),
  );
});

it("reports an unavailable status, and stays silent for a finished venue", async () => {
  jest.useFakeTimers();
  (getSetupStatus as jest.Mock).mockRejectedValue(new Error("offline"));
  const onViewChange = jest.fn();
  try {
    const { container } = render(
      <OnboardingHub
        {...baseProps}
        onboardingCompletedAt="2020-01-01T00:00:00Z"
        onViewChange={onViewChange}
      />,
    );
    expect(onViewChange).toHaveBeenLastCalledWith("loading");
    for (const ms of [0, 500, 1_000]) {
      await act(async () => {
        jest.advanceTimersByTime(ms);
        await Promise.resolve();
      });
    }
    expect(onViewChange).toHaveBeenLastCalledWith("unavailable");
    expect(container.firstChild).toBeNull();
  } finally {
    jest.useRealTimers();
  }
});

it("celebration renders a dismiss (X) button", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(completeStatus);
  render(
    <OnboardingHub
      {...baseProps}
      onboardingCompletedAt={new Date().toISOString()}
    />,
  );
  const dismiss = await screen.findByRole("button", {
    name: /setupProgress\.celebration\.dismiss/,
  });
  expect(dismiss).toBeInTheDocument();
});

it("dismissing the celebration hides the card and writes the dismissed flag", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(completeStatus);
  const { container } = render(
    <OnboardingHub
      {...baseProps}
      onboardingCompletedAt={new Date().toISOString()}
    />,
  );
  const dismiss = await screen.findByRole("button", {
    name: /setupProgress\.celebration\.dismiss/,
  });
  fireEvent.click(dismiss);
  expect(localStorage.getItem("payverge_hub_celebration_dismissed_42")).toBe(
    "1",
  );
  await waitFor(() => expect(container.firstChild).toBeNull());
});

it("does not show the celebration when the dismissed flag is already set", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(completeStatus);
  localStorage.setItem("payverge_hub_celebration_dismissed_42", "1");
  const { container } = render(
    <OnboardingHub
      {...baseProps}
      onboardingCompletedAt={new Date().toISOString()}
    />,
  );
  await waitFor(() =>
    expect((getSetupStatus as jest.Mock).mock.calls.length).toBe(1),
  );
  await waitFor(() => expect(container.firstChild).toBeNull());
  expect(screen.queryByText(/setupProgress\.celebration\.title/)).toBeNull();
});

it("reports onViewChange with hidden after the celebration is dismissed", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(completeStatus);
  const onViewChange = jest.fn();
  render(
    <OnboardingHub
      {...baseProps}
      onboardingCompletedAt={new Date().toISOString()}
      onViewChange={onViewChange}
    />,
  );
  const dismiss = await screen.findByRole("button", {
    name: /setupProgress\.celebration\.dismiss/,
  });
  fireEvent.click(dismiss);
  await waitFor(() => expect(onViewChange).toHaveBeenLastCalledWith("hidden"));
});

it("celebration dismissal does not affect the incomplete-checklist mode", async () => {
  (getSetupStatus as jest.Mock).mockResolvedValueOnce(incompleteStatus);
  localStorage.setItem("payverge_hub_celebration_dismissed_42", "1");
  render(<OnboardingHub {...baseProps} />);
  await screen.findByText(/setupProgress\.incomplete\.stepsLeft/);
});

it.each([null, new Date().toISOString(), "2020-01-01T00:00:00Z"])(
  "Reopen setup shows the checklist of a finished venue (completed %s)",
  async (completedAt) => {
    (getSetupStatus as jest.Mock).mockResolvedValue(doneStatus);
    sessionStorage.setItem("payverge_hub_force_show_42", "1");
    const { container } = render(
      <OnboardingHub {...baseProps} onboardingCompletedAt={completedAt} />,
    );
    fireEvent.click(
      await screen.findByRole("button", {
        name: /setupProgress\.complete\.close/,
      }),
    );
    expect(screen.queryByText(/setupProgress\.complete\.title/)).toBeNull();
    if (completedAt === "2020-01-01T00:00:00Z") {
      expect(container.firstChild).toBeNull();
    }
    expect(completeOnboarding).toHaveBeenCalledTimes(completedAt ? 0 : 1);
  },
);
