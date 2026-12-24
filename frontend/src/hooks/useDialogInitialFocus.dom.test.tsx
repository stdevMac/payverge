/** @jest-environment jsdom */
import React from "react";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import {
  Dropdown,
  DropdownItem,
  DropdownMenu,
  DropdownTrigger,
  Input,
  Modal,
  ModalContent,
} from "@nextui-org/react";
import ConfirmationModal from "@/components/business/modals/ConfirmationModal";
import { useDialogInitialFocus } from "./useDialogInitialFocus";

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }),
  getTranslation: (key: string) => key,
}));

const settle = () =>
  act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 50));
  });

function MenuWithConfirmation() {
  const [open, setOpen] = React.useState(false);
  return (
    <>
      <Dropdown>
        <DropdownTrigger>
          <button type="button">More</button>
        </DropdownTrigger>
        <DropdownMenu aria-label="More">
          <DropdownItem key="delete" onPress={() => setOpen(true)}>
            Delete
          </DropdownItem>
        </DropdownMenu>
      </Dropdown>
      <ConfirmationModal
        isOpen={open}
        onOpenChange={() => setOpen(false)}
        title="Delete it?"
        description="No way back"
        onConfirm={() => {}}
      />
    </>
  );
}

it("moves focus into a confirmation that a screen reader opens from a menu", async () => {
  render(<MenuWithConfirmation />);
  await userEvent.click(screen.getByRole("button", { name: "More" }));
  const item = await screen.findByRole("menuitem", { name: "Delete" });
  // A running transition makes react-aria postpone its own focus call.
  const transition = new Event("transitionrun", { bubbles: true });
  Object.assign(transition, { propertyName: "opacity" });
  act(() => void document.body.dispatchEvent(transition));
  // A click without pointer events is what assistive technology sends.
  act(() => item.click());
  await settle();

  expect(screen.getByRole("dialog").contains(document.activeElement)).toBe(true);
  await userEvent.keyboard("{Escape}");
  await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
});

it("leaves focus on a field that already took it", async () => {
  function Form() {
    const ref = useDialogInitialFocus(true);
    return (
      <Modal ref={ref} isOpen>
        <ModalContent>
          <Input aria-label="Name" autoFocus />
        </ModalContent>
      </Modal>
    );
  }
  await userEvent.keyboard("{Tab}");
  render(<Form />);
  await settle();
  expect(document.activeElement).toBe(screen.getByLabelText("Name"));
});
