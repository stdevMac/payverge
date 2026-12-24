/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import {
  checklistsApi,
  documentsApi,
  pollsApi,
  recognitionApi,
} from "@/api/engagement";
import { logbookApi } from "@/api/logbook";
import { getBusinessStaff } from "@/api/staff";
import { timeclockApi } from "@/api/timeclock";
import ChecklistRunnerContainer from "./ChecklistRunnerContainer";
import DocumentsContainer from "./DocumentsContainer";
import HoursHistory from "./HoursHistory";
import LogbookContainer from "./LogbookContainer";
import PollsContainer from "./PollsContainer";
import ShoutoutsContainer from "./ShoutoutsContainer";

const mockShowError = jest.fn();
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));
jest.mock("@/contexts/ToastContext", () => ({
  useToast: () => ({ showSuccess: jest.fn(), showError: mockShowError }),
}));
jest.mock("@/api/engagement", () => ({
  checklistsApi: { listRuns: jest.fn(), getRunDetail: jest.fn() },
  documentsApi: { list: jest.fn() },
  pollsApi: { list: jest.fn(), results: jest.fn() },
  recognitionApi: { list: jest.fn(), send: jest.fn() },
}));
jest.mock("@/api/logbook", () => ({
  logbookApi: { listRecent: jest.fn(), create: jest.fn() },
}));
jest.mock("@/api/scheduleSettings", () => ({
  scheduleSettingsApi: { get: jest.fn().mockResolvedValue({}) },
}));
jest.mock("@/api/timeclock", () => ({
  timeclockApi: { listMineRange: jest.fn() },
}));
jest.mock("@/api/staff", () => ({
  getBusinessStaff: jest.fn().mockResolvedValue({ staff: [] }),
}));

const checklistLabels = new Proxy(
  {},
  { get: (_target, key) => `checklist.${String(key)}` },
) as React.ComponentProps<typeof ChecklistRunnerContainer>["labels"];
const hoursLabels = new Proxy(
  {},
  { get: (_target, key) => `hours.${String(key)}` },
) as React.ComponentProps<typeof HoursHistory>["labels"];

const wrap = (ui: React.ReactElement) =>
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      {ui}
    </QueryClientProvider>,
  );
const retry = () => screen.findByRole("button", { name: /loadError\.retry/ });

beforeEach(() => jest.clearAllMocks());

it.each<[string, jest.Mock, unknown, React.ReactElement, RegExp]>([
  ["documents", documentsApi.list as jest.Mock, { documents: [], acked: {} }, <DocumentsContainer key="d" businessId="42" />, /documents\.empty$/],
  ["checklists", checklistsApi.listRuns as jest.Mock, [], <ChecklistRunnerContainer key="c" businessId="42" locale="en" labels={checklistLabels} />, /checklist\.empty$/],
  ["polls", pollsApi.list as jest.Mock, [], <PollsContainer key="p" businessId="42" />, /polls\.empty$/],
  ["shout-outs", recognitionApi.list as jest.Mock, [], <ShoutoutsContainer key="s" businessId="42" currentStaffId={7} />, /recognition\.empty$/],
  ["logbook", logbookApi.listRecent as jest.Mock, [], <LogbookContainer key="l" businessId="42" />, /emptyTitle$/],
  ["hours", timeclockApi.listMineRange as jest.Mock, [], <HoursHistory key="h" businessId="42" locale="en" labels={hoursLabels} />, /hours\.empty$/],
])("%s: a failed load offers a retry, not an empty list", async (_name, load, data, ui, empty) => {
  load.mockRejectedValueOnce(new Error("offline")).mockResolvedValue(data);
  wrap(ui);
  const button = await retry();
  expect(screen.queryByText(empty)).not.toBeInTheDocument();
  fireEvent.click(button);
  expect(await screen.findByText(empty)).toBeInTheDocument();
});

it("a checklist that fails to open offers a retry", async () => {
  (checklistsApi.listRuns as jest.Mock).mockResolvedValue([
    { id: 1, shift_id: null, for_date: "2026-06-30T00:00:00Z", status: "pending" },
  ]);
  (checklistsApi.getRunDetail as jest.Mock).mockRejectedValue(new Error("offline"));
  wrap(
    <ChecklistRunnerContainer businessId="42" locale="en" labels={checklistLabels} />,
  );
  fireEvent.click(await screen.findByRole("button", { name: /^checklist\.openRun/ }));
  expect(await retry()).toBeInTheDocument();
  expect(screen.queryByText("checklist.itemsEmpty")).not.toBeInTheDocument();
});

it("shows a checklist's own date in every device timezone, and only onboarding ones there", async () => {
  (checklistsApi.listRuns as jest.Mock).mockResolvedValue([
    { id: 1, shift_id: null, for_date: "2026-06-30T00:00:00Z", status: "pending", template_name: "New hire", template_kind: "onboarding" },
    { id: 2, shift_id: null, for_date: "2026-06-30T00:00:00Z", status: "pending", template_name: "Closing", template_kind: "closing" },
  ]);
  const { unmount } = wrap(
    <ChecklistRunnerContainer businessId="42" locale="en" labels={checklistLabels} />,
  );
  expect(await screen.findAllByText("Tue, Jun 30")).toHaveLength(2);
  unmount();
  wrap(
    <ChecklistRunnerContainer businessId="42" locale="en" labels={checklistLabels} onboardingOnly />,
  );
  expect(await screen.findByText("New hire")).toBeInTheDocument();
  expect(screen.queryByText("Closing")).not.toBeInTheDocument();
});

it("offers only people who still work here for a shout-out", async () => {
  (recognitionApi.list as jest.Mock).mockResolvedValue([
    { id: 1, from_staff_id: 9, to_staff_id: 7, message: "Thanks", emoji: "", visibility: "team", created_at: "2026-06-30T00:00:00Z" },
  ]);
  (getBusinessStaff as jest.Mock).mockResolvedValueOnce({
    staff: [
      { id: 7, name: "Me", is_active: true },
      { id: 8, name: "Ana", is_active: true },
      { id: 9, name: "Gone", is_active: false },
    ],
  });
  const { container } = wrap(<ShoutoutsContainer businessId="42" currentStaffId={7} />);
  // Their name still reads on what they sent.
  expect(await screen.findByText(/Gone/)).toBeInTheDocument();
  const options = Array.from(container.querySelectorAll("option"), (o) => o.textContent);
  expect(options).toContain("Ana");
  expect(options).not.toContain("Gone");
});

it("keeps a logbook note that could not be saved, and clears it once saved", async () => {
  (logbookApi.listRecent as jest.Mock).mockResolvedValue([]);
  (logbookApi.create as jest.Mock)
    .mockRejectedValueOnce(new Error("offline"))
    .mockResolvedValue({ id: 1 });
  wrap(<LogbookContainer businessId="42" />);
  const note = screen.getByLabelText("staffLogbook.contentLabel");
  const submit = screen.getByRole("button", { name: "staffLogbook.submit" });
  fireEvent.change(note, { target: { value: "Fan rattling" } });
  fireEvent.click(submit);
  await waitFor(() =>
    expect(mockShowError).toHaveBeenCalledWith("staffLogbook.saveError"),
  );
  expect(note).toHaveValue("Fan rattling");

  await waitFor(() => expect(submit).toBeEnabled());
  fireEvent.click(submit);
  await waitFor(() => expect(note).toHaveValue(""));
  // No date: the server files it under the venue's day.
  expect(logbookApi.create).toHaveBeenLastCalledWith("42", {
    category: "sales",
    content: "Fan rattling",
  });
});
