/** @jest-environment jsdom */
import { render } from "@testing-library/react";

const mockShowWarning = jest.fn();
jest.mock("@/contexts/ToastContext", () => ({
  useToast: () => ({ showWarning: mockShowWarning }),
}));

import { LegacyOfflineQueueNotice } from "./LegacyOfflineQueueNotice";

const entry = { id: "a", method: "POST", url: "/inside/bills/5/items", body: "{}", timestamp: 1, retries: 0 };

beforeEach(() => {
  mockShowWarning.mockClear();
  localStorage.clear();
});

it("deletes what 1.0.3 queued, sends nothing and tells staff once", () => {
  global.fetch = jest.fn();
  localStorage.setItem("payverge:mutation-queue:staff:7", JSON.stringify([entry, entry]));
  localStorage.setItem("payverge:mutation-queue:user:1", JSON.stringify([entry]));
  localStorage.setItem("payverge:mutation-queue:user:2", "not json");
  localStorage.setItem("locale", "en");

  render(<LegacyOfflineQueueNotice />).unmount();
  render(<LegacyOfflineQueueNotice />);

  expect(Object.keys(localStorage)).toEqual(["locale"]);
  expect(mockShowWarning).toHaveBeenCalledTimes(1);
  expect(mockShowWarning).toHaveBeenCalledWith(
    "Actions made offline were not sent (3)",
    expect.stringContaining("Check recent bills"),
    0,
  );
  expect(global.fetch).not.toHaveBeenCalled();
});

it("says nothing when the old list is empty", () => {
  localStorage.setItem("payverge:mutation-queue:staff:7", "[]");
  render(<LegacyOfflineQueueNotice />);
  expect(localStorage).toHaveLength(0);
  expect(mockShowWarning).not.toHaveBeenCalled();
});
