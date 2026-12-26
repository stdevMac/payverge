/** @jest-environment jsdom */
import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));

jest.mock("@/components/staff/StaffPinModal", () => ({
  __esModule: true,
  default: ({
    staffId,
    onSaved,
    onClose,
  }: {
    staffId: number;
    onSaved: (pin: string) => void;
    onClose: () => void;
  }) => (
    <div>
      <button
        onClick={() => {
          onSaved("4829");
          onClose();
        }}
      >
        choose PIN {staffId}
      </button>
      <button onClick={onClose}>not now</button>
    </div>
  ),
}));

import { ManagerPinProvider, useWithManagerPin } from "../ManagerPinProvider";

const httpError = (status: number, data: object) =>
  Object.assign(new Error(`HTTP ${status}`), { response: { status, data } });

/** Starts a request that asks for a PIN, then answers the PIN with `retry`. */
async function submitPin(retry: () => Promise<string>) {
  const outcome: { value?: string; error?: unknown } = {};
  const request = jest
    .fn<Promise<string>, [string?]>()
    .mockRejectedValueOnce(httpError(403, { code: "pin_required" }))
    .mockImplementation(retry);
  function Action() {
    const { withManagerPin } = useWithManagerPin();
    return (
      <button
        onClick={() => {
          withManagerPin(request).then(
            (value) => (outcome.value = value),
            (error) => (outcome.error = error),
          );
        }}
      >
        refund
      </button>
    );
  }
  render(
    <ManagerPinProvider>
      <Action />
    </ManagerPinProvider>,
  );
  fireEvent.click(screen.getByText("refund"));
  await screen.findByText("managerPin.title");
  for (const key of ["1", "2", "3", "4", "Enter"]) {
    fireEvent.keyDown(window, { key });
  }
  await waitFor(() => expect(request).toHaveBeenLastCalledWith("1234"));
  await act(async () => {});
  return outcome;
}

it("hands a failure that is not about the PIN to the caller and closes", async () => {
  const refused = httpError(409, { error: "Payment was already refunded" });
  const outcome = await submitPin(() => Promise.reject(refused));
  expect(outcome.error).toBe(refused);
  await waitFor(() =>
    expect(screen.queryByText("managerPin.title")).not.toBeInTheDocument(),
  );
});

it.each([
  [403, { code: "pin_invalid", error: "Wrong PIN" }, "managerPin.invalidPin"],
  [429, { code: "RATE_LIMITED", error: "Too many wrong PINs" }, "managerPin.locked"],
])("keeps the dialog open when the PIN is refused with %s", async (status, data, message) => {
  const outcome = await submitPin(() => Promise.reject(httpError(status, data)));
  expect(await screen.findByText(message)).toBeInTheDocument();
  expect(screen.getByText("managerPin.title")).toBeInTheDocument();
  expect(outcome).toEqual({});
});

it("returns the result of the accepted request", async () => {
  const outcome = await submitPin(() => Promise.resolve("done"));
  expect(outcome).toEqual({ value: "done" });
});

it("asks for the own PIN of the person who is signed in", async () => {
  function Action() {
    const { withManagerPin } = useWithManagerPin();
    return (
      <button
        onClick={() =>
          void withManagerPin(() =>
            Promise.reject(httpError(403, { code: "pin_required" })),
          ).catch(() => undefined)
        }
      >
        refund
      </button>
    );
  }
  render(
    <ManagerPinProvider signedInAs="Marta">
      <Action />
    </ManagerPinProvider>,
  );
  fireEvent.click(screen.getByText("refund"));
  expect(await screen.findByText("managerPin.ownPinFor")).toBeInTheDocument();
});

describe("somebody who has no PIN yet", () => {
  const notSet = () =>
    Promise.reject(httpError(403, { code: "pin_not_set", error: "Set a PIN" }));

  function renderVoid(request: (pin?: string) => Promise<string>, done: jest.Mock) {
    function Action() {
      const { withManagerPin } = useWithManagerPin();
      return (
        <button onClick={() => void withManagerPin(request).then(done, done)}>
          void
        </button>
      );
    }
    render(
      <ManagerPinProvider pinOwner={{ staffId: 7, businessId: "42" }}>
        <Action />
      </ManagerPinProvider>,
    );
    fireEvent.click(screen.getByText("void"));
  }

  it("chooses one and the void goes on with it", async () => {
    const request = jest.fn((pin?: string) =>
      pin ? Promise.resolve("voided") : notSet(),
    );
    const done = jest.fn();
    renderVoid(request, done);
    fireEvent.click(await screen.findByText("choose PIN 7"));
    await waitFor(() => expect(done).toHaveBeenCalledWith("voided"));
    expect(request).toHaveBeenLastCalledWith("4829");
    expect(screen.queryByText("choose PIN 7")).toBeNull();
  });

  it("changes nothing when the person leaves the dialog", async () => {
    const request = jest.fn(notSet);
    const done = jest.fn();
    renderVoid(request, done);
    fireEvent.click(await screen.findByText("not now"));
    await waitFor(() =>
      expect(done).toHaveBeenCalledWith(new Error("PIN entry cancelled")),
    );
    expect(request).toHaveBeenCalledTimes(1);
  });
});
