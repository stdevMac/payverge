/** @jest-environment jsdom */
import React, { useState } from "react";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Button, Input, Modal, ModalContent } from "@nextui-org/react";
import { DialogFocusGuard } from "./DialogFocusGuard";

const dialog = (name: string) => screen.getByRole("dialog", { name });

/** Saves on Enter; every control is disabled until `finish` is called. */
let finish: () => void = () => undefined;
function Saving({ removeRow = false }: { removeRow?: boolean }) {
  const [saving, setSaving] = useState(false);
  const [row, setRow] = useState(true);
  const save = () => {
    setSaving(true);
    finish = () => {
      setSaving(false);
      if (removeRow) setRow(false);
    };
  };
  return (
    <Modal isOpen aria-label="Bill">
      <ModalContent>
        <form
          onSubmit={(event) => {
            event.preventDefault();
            save();
          }}
        >
          <Input aria-label="Amount" isDisabled={saving} />
          <Button type="submit" isLoading={saving}>
            Save
          </Button>
          {row ? (
            <Button onPress={save} isDisabled={saving}>
              Remove
            </Button>
          ) : null}
        </form>
      </ModalContent>
    </Modal>
  );
}

const renderSaving = (props: { removeRow?: boolean } = {}) =>
  render(
    <>
      <DialogFocusGuard />
      <Saving {...props} />
    </>,
  );

it("keeps the focus in the dialog while it saves, and gives it back", async () => {
  renderSaving();
  const save = screen.getByRole("button", { name: "Save" });
  // Enter in the field presses the button, and that takes the focus.
  await userEvent.click(screen.getByLabelText("Amount"));
  await userEvent.keyboard("{Enter}");
  expect(save).toBeDisabled();
  await waitFor(() => expect(dialog("Bill")).toHaveFocus());
  act(() => finish());
  await waitFor(() => expect(save).toHaveFocus());
});

it("stays in the dialog when the button is gone afterwards", async () => {
  renderSaving({ removeRow: true });
  screen.getByRole("button", { name: "Remove" }).focus();
  await userEvent.keyboard("{Enter}");
  await waitFor(() => expect(dialog("Bill")).toHaveFocus());
  act(() => finish());
  await waitFor(() =>
    expect(screen.queryByRole("button", { name: "Remove" })).toBeNull(),
  );
  expect(dialog("Bill")).toHaveFocus();
});

it("leaves the focus alone when the person moved on", async () => {
  renderSaving();
  await userEvent.click(screen.getByLabelText("Amount"));
  await userEvent.keyboard("{Enter}");
  await waitFor(() => expect(dialog("Bill")).toHaveFocus());
  // A tap on the dialog itself: a phone must not open its keyboard again.
  await userEvent.click(dialog("Bill"));
  act(() => finish());
  await waitFor(() => expect(screen.getByLabelText("Amount")).toBeEnabled());
  await act(() => new Promise((resolve) => setTimeout(resolve, 50)));
  expect(dialog("Bill")).toHaveFocus();
});

/** A button that asks for a PIN in a second dialog, as in the bill editor. */
function WithPin({ inDialog }: { inDialog: boolean }) {
  const [asking, setAsking] = useState(false);
  const button = (
    <Button isDisabled={asking} onPress={() => setAsking(true)}>
      Decrease
    </Button>
  );
  return (
    <>
      {inDialog ? (
        <Modal isOpen aria-label="Bill" disableAnimation>
          <ModalContent>{button}</ModalContent>
        </Modal>
      ) : (
        button
      )}
      <Modal
        isOpen={asking}
        onClose={() => setAsking(false)}
        aria-label="PIN"
        disableAnimation
      >
        <ModalContent>
          <Button onPress={() => setAsking(false)}>Confirm</Button>
        </ModalContent>
      </Modal>
    </>
  );
}

it.each([true, false])(
  "gives the focus back to the button that asked for a PIN (in a dialog: %s)",
  async (inDialog) => {
    render(
      <>
        <DialogFocusGuard />
        <WithPin inDialog={inDialog} />
      </>,
    );
    screen.getByRole("button", { name: "Decrease" }).focus();
    await userEvent.keyboard("{Enter}");
    const confirm = await screen.findByRole("button", { name: "Confirm" });
    confirm.focus();
    await userEvent.keyboard("{Enter}");
    await waitFor(() =>
      expect(screen.queryByRole("dialog", { name: "PIN" })).toBeNull(),
    );
    await waitFor(() =>
      expect(screen.getByRole("button", { name: "Decrease" })).toHaveFocus(),
    );
  },
);

/** What NextUI leaves on the page while a dialog is open. */
function Covered() {
  return (
    <>
      <DialogFocusGuard />
      <div aria-hidden="true">
        <button type="button">View bill</button>
      </div>
      <section role="dialog" aria-modal="true" aria-label="Bill" tabIndex={-1}>
        <button type="button">Edit items</button>
      </section>
      <button type="button">Option in a list opened from the dialog</button>
    </>
  );
}

// After a dish was voided, the focus went to the button behind the bill.
it("takes the focus back from the page behind an open dialog", async () => {
  render(<Covered />);
  const edit = screen.getByRole("button", { name: "Edit items" });
  act(() => edit.focus());
  act(() => screen.getByText("View bill").focus());
  await waitFor(() => expect(edit).toHaveFocus());

  const option = screen.getByText("Option in a list opened from the dialog");
  act(() => option.focus());
  await act(() => new Promise((resolve) => setTimeout(resolve, 60)));
  expect(option).toHaveFocus();
});
