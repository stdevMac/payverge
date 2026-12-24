/** @jest-environment jsdom */
import React from "react";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { toast } from "react-hot-toast";
import { positionsApi } from "@/api/positions";
import StaffPositionsSection, {
  type StaffPositionsSectionProps,
} from "./StaffPositionsSection";

jest.mock("react-hot-toast", () => ({
  toast: { success: jest.fn(), error: jest.fn() },
}));
jest.mock("@/api/positions", () => ({
  positionsApi: {
    list: jest.fn(),
    listForStaff: jest.fn(),
    assign: jest.fn(),
    unassign: jest.fn(),
    getRate: jest.fn(),
    setRate: jest.fn(),
  },
}));
const api = positionsApi as jest.Mocked<typeof positionsApi>;

const labels: StaffPositionsSectionProps["labels"] = {
  title: "Positions",
  subtitle: "What they work",
  empty: "No positions yet",
  primary: "Primary",
  makePrimary: "Make primary",
  rate: "Hourly rate",
  rateHint: "How actual cost is priced",
  saveRate: "Save rate",
  rateSaved: "Rate saved",
  ratedError: "Has a rate",
  saveError: "Could not save",
  invalidAmount: "Not a valid amount",
  loadError: "Could not load",
  retry: "Retry",
  loading: "Loading",
};
const position = (id: number, name: string) => ({
  id,
  business_id: 42,
  name,
  color_hex: "",
  department: "FOH",
  is_active: true,
  sort_order: 0,
});
/** In-memory staff_positions rows, so the section sees its own writes. */
let links: { position_id: number; is_primary: boolean }[];

function renderSection(props: Partial<StaffPositionsSectionProps> = {}) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const invalidate = jest.spyOn(qc, "invalidateQueries");
  render(
    <QueryClientProvider client={qc}>
      <StaffPositionsSection
        businessId="42"
        staffId={9}
        labels={labels}
        {...props}
      />
    </QueryClientProvider>,
  );
  return { invalidate };
}

beforeEach(() => {
  jest.clearAllMocks();
  links = [];
  api.list.mockResolvedValue([position(1, "Server"), position(2, "Host")]);
  api.listForStaff.mockImplementation(async () =>
    links.map((l) => ({ id: l.position_id, business_id: 42, staff_id: 9, ...l })),
  );
  api.assign.mockImplementation(async (_b, _s, id, primary) => {
    links = links
      .filter((l) => l.position_id !== id)
      .map((l) => (primary ? { ...l, is_primary: false } : l))
      .concat({ position_id: id, is_primary: primary });
  });
  api.unassign.mockImplementation(async (_b, _s, id) => {
    links = links.filter((l) => l.position_id !== id);
  });
});

it("makes the first position primary, the next one not, and refreshes who sees shifts and channels", async () => {
  const { invalidate } = renderSection();
  await userEvent.click(await screen.findByRole("checkbox", { name: /Server/ }));
  expect(api.assign).toHaveBeenLastCalledWith("42", 9, 1, true);
  expect(await screen.findByText("Primary")).toBeInTheDocument();
  expect(invalidate).toHaveBeenCalledWith({ queryKey: ["coverage", "42"] });
  expect(invalidate).toHaveBeenCalledWith({ queryKey: ["chat", "42"] });

  await userEvent.click(screen.getByRole("checkbox", { name: /Host/ }));
  expect(api.assign).toHaveBeenLastCalledWith("42", 9, 2, false);
  await userEvent.click(
    await screen.findByRole("button", { name: "Make primary: Host" }),
  );
  expect(api.assign).toHaveBeenLastCalledWith("42", 9, 2, true);
});

it("hands the primary flag on when the primary position is removed", async () => {
  links = [
    { position_id: 1, is_primary: true },
    { position_id: 2, is_primary: false },
  ];
  renderSection();
  await userEvent.click(await screen.findByRole("checkbox", { name: /Server/ }));
  expect(api.unassign).toHaveBeenCalledWith("42", 9, 1);
  await waitFor(() =>
    expect(api.assign).toHaveBeenCalledWith("42", 9, 2, true),
  );
});

it("explains why a position with a pay rate stays", async () => {
  links = [{ position_id: 1, is_primary: true }];
  api.unassign.mockRejectedValue({ response: { status: 403 } });
  renderSection();
  await userEvent.click(await screen.findByRole("checkbox", { name: /Server/ }));
  await waitFor(() => expect(toast.error).toHaveBeenCalledWith("Has a rate"));
  expect(screen.getByRole("checkbox", { name: /Server/ })).toBeChecked();
});

it("shows and saves the pay rate for the owner only", async () => {
  links = [{ position_id: 1, is_primary: true }];
  api.getRate.mockResolvedValue(12.5 as never);
  api.setRate.mockResolvedValue();
  renderSection({ canSetRate: true });
  const input = await screen.findByDisplayValue("12.5");
  expect(screen.getByText("How actual cost is priced")).toBeInTheDocument();
  await userEvent.clear(input);
  await userEvent.type(input, "14");
  await userEvent.click(screen.getByRole("button", { name: "Save rate: Server" }));
  expect(api.setRate).toHaveBeenCalledWith("42", 9, 1, 14);

  // Read like the pay in the compensation form: a comma is a decimal separator,
  // and an amount that can be read two ways is refused.
  await userEvent.clear(input);
  await userEvent.type(input, "14,50");
  await userEvent.click(screen.getByRole("button", { name: "Save rate: Server" }));
  expect(api.setRate).toHaveBeenLastCalledWith("42", 9, 1, 14.5);
  await userEvent.clear(input);
  await userEvent.type(input, "1.500");
  expect(screen.getByText("Not a valid amount")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Save rate: Server" })).toBeDisabled();
});

it("never asks for the pay rate for anyone else", async () => {
  links = [{ position_id: 1, is_primary: true }];
  renderSection();
  await screen.findByText("Primary");
  expect(api.getRate).not.toHaveBeenCalled();
  expect(screen.queryByLabelText(/Hourly rate/)).not.toBeInTheDocument();
  expect(screen.queryByText("How actual cost is priced")).toBeNull();
});
