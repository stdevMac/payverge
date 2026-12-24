/** @jest-environment jsdom */
import React from "react";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import DocumentComposer from "./DocumentComposer";
import { documentsApi } from "@/api/engagement";

const COPY: Record<string, string> = {
  "dashboard.engagement.documents.ackCount": "{acked} of {total} confirmed",
  "dashboard.engagement.documents.ackPending": "Waiting on: {names}",
  "dashboard.engagement.documents.ackConfirmedBy": "Confirmed by: {names}",
};
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }),
  getTranslation: (key: string) => COPY[key] ?? key,
}));
jest.mock("@/contexts/ToastContext", () => ({
  useToast: () => ({ showSuccess: jest.fn(), showError: jest.fn() }),
}));
jest.mock("@/api/engagement", () => ({
  documentsApi: { list: jest.fn(), create: jest.fn(), update: jest.fn(), acks: jest.fn() },
}));
jest.mock("@/api/positions", () => ({
  positionsApi: { list: jest.fn().mockResolvedValue([]) },
}));

const api = documentsApi as jest.Mocked<typeof documentsApi>;
const k = (key: string) => `dashboard.engagement.documents.${key}`;
const doc = (id: number, require_ack: boolean) => ({
  id, business_id: 42, title: `Doc ${id}`, url: "", content: "x", version: 2,
  require_ack, audience_filter: "all", created_at: "",
});

function renderComposer() {
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <DocumentComposer businessId="42" />
    </QueryClientProvider>,
  );
}

beforeEach(() => {
  jest.clearAllMocks();
  api.list.mockResolvedValue({ documents: [], acked: {} });
  api.create.mockResolvedValue(doc(1, false));
});

it("publishes a link typed without https:// as a full link", async () => {
  renderComposer();
  await userEvent.type(screen.getByLabelText(k("docTitle")), "Handbook");
  await userEvent.type(screen.getByLabelText(k("link")), "example.com/handbook");
  await userEvent.click(screen.getByRole("button", { name: k("save") }));
  await waitFor(() =>
    expect(api.create).toHaveBeenCalledWith(
      "42",
      expect.objectContaining({ url: "https://example.com/handbook" }),
    ),
  );
});

it("explains a link that is not a web address instead of publishing it", async () => {
  renderComposer();
  await userEvent.type(screen.getByLabelText(k("docTitle")), "Handbook");
  await userEvent.type(screen.getByLabelText(k("link")), "see the office");
  await userEvent.click(screen.getByRole("button", { name: k("save") }));
  expect(await screen.findByText(k("linkError"))).toBeInTheDocument();
  expect(api.create).not.toHaveBeenCalled();
});

it("names who has and has not confirmed, once opened", async () => {
  api.list.mockResolvedValue({ documents: [doc(1, true), doc(2, false)], acked: {} });
  api.acks.mockResolvedValue({
    document_id: 1,
    version: 2,
    acked: [{ staff_id: 7, name: "Ana" }],
    pending: [{ staff_id: 8, name: "Bo" }, { staff_id: 9, name: "Cy" }],
  });
  renderComposer();
  // Only the document that asks for confirmation offers it.
  const view = await screen.findByRole("button", { name: k("viewAcks") });
  expect(api.acks).not.toHaveBeenCalled();
  await userEvent.click(view);
  expect(await screen.findByText("1 of 3 confirmed")).toBeInTheDocument();
  expect(screen.getByText("Waiting on: Bo, Cy")).toBeInTheDocument();
  expect(screen.getByText("Confirmed by: Ana")).toBeInTheDocument();
  expect(api.acks).toHaveBeenCalledWith("42", 1);
});

it("offers a retry when the confirmations do not load", async () => {
  api.list.mockResolvedValue({ documents: [doc(1, true)], acked: {} });
  api.acks.mockRejectedValueOnce(new Error("offline")).mockResolvedValue({
    document_id: 1, version: 2, acked: [], pending: [{ staff_id: 8, name: "Bo" }],
  });
  renderComposer();
  await userEvent.click(await screen.findByRole("button", { name: k("viewAcks") }));
  await userEvent.click(await screen.findByRole("button", { name: /loadError\.retry/ }));
  expect(await screen.findByText("0 of 1 confirmed")).toBeInTheDocument();
});
