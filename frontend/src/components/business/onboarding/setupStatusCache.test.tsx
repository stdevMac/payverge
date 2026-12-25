/** @jest-environment jsdom */
import { act, renderHook } from "@testing-library/react";
import type { SetupStatusResponse } from "@/api/onboarding";
import {
  publishSetupStatus,
  readSetupStatus,
  useSetupStatus,
} from "./setupStatusCache";

const status = (required_done: boolean) =>
  ({ steps: {}, required_done }) as SetupStatusResponse;

beforeEach(() => sessionStorage.clear());

it("tells every reader of the venue about a new status", () => {
  const { result } = renderHook(() => useSetupStatus(7));
  const other = renderHook(() => useSetupStatus(8));
  expect(result.current).toBeNull();
  act(() => publishSetupStatus(7, status(false)));
  expect(result.current?.required_done).toBe(false);
  act(() => publishSetupStatus(7, status(true)));
  expect(result.current?.required_done).toBe(true);
  expect(other.result.current).toBeNull();
});

it("treats an unreadable entry as unknown", () => {
  publishSetupStatus(7, status(true));
  sessionStorage.setItem("payverge_hub_status_7", "{oops");
  expect(readSetupStatus(7)).toBeNull();
});
