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
  logbookApi: { list: jest.fn(), create: jest.fn() },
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
  ["logbook", logbookApi.list as jest.Mock, [], <LogbookContainer key="l" businessId="42" />, /emptyTitle$/],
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
  fireEvent.click(await screen.findByRole("button", { name: "checklist.openRun" }));
  expect(await retry()).toBeInTheDocument();
  expect(screen.queryByText("checklist.itemsEmpty")).not.toBeInTheDocument();
});

it("keeps a logbook note that could not be saved, and clears it once saved", async () => {
  (logbookApi.list as jest.Mock).mockResolvedValue([]);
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
});
