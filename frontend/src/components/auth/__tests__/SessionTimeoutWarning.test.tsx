/** @jest-environment jsdom */
import React from "react";
import { Modal, ModalBody, ModalContent } from "@nextui-org/react";
import { act, render, screen, fireEvent } from "@testing-library/react";
import SessionTimeoutWarning from "../SessionTimeoutWarning";

describe("SessionTimeoutWarning", () => {
  it("renders nothing when not expired", () => {
    const { container } = render(
      <SessionTimeoutWarning isExpired={false} onLogin={jest.fn()} />,
    );
    expect(container.firstChild).toBeNull();
  });

  it("renders expired modal when isExpired is true", () => {
    render(<SessionTimeoutWarning isExpired={true} onLogin={jest.fn()} />);
    expect(screen.getByText(/session expired/i)).toBeTruthy();
    expect(screen.getByRole("button", { name: /log in again/i })).toBeTruthy();
  });

  it("calls onLogin when login button clicked", () => {
    const onLogin = jest.fn();
    render(<SessionTimeoutWarning isExpired={true} onLogin={onLogin} />);
    fireEvent.click(screen.getByRole("button", { name: /log in again/i }));
    expect(onLogin).toHaveBeenCalledTimes(1);
  });

  it("is a named modal dialog that takes and keeps keyboard focus", () => {
    // jsdom has no layout, so give elements a client rect.
    const rects = jest
      .spyOn(HTMLElement.prototype, "getClientRects")
      .mockReturnValue([{}] as unknown as DOMRectList);
    render(
      <>
        <button type="button">Behind</button>
        <SessionTimeoutWarning isExpired={true} onLogin={jest.fn()} />
      </>,
    );

    const dialog = screen.getByRole("alertdialog", {
      name: /session expired/i,
    });
    expect(dialog).toHaveAttribute("aria-modal", "true");
    expect(dialog).toHaveAccessibleDescription();
    const login = screen.getByRole("button", { name: /log in again/i });
    expect(login).toHaveFocus();

    screen.getByRole("button", { name: "Behind" }).focus();
    fireEvent.keyDown(document.activeElement!, { key: "Tab" });
    expect(login).toHaveFocus();

    fireEvent.keyDown(login, { key: "Escape" });
    expect(dialog).toBeInTheDocument();
    rects.mockRestore();
  });

  it("stays reachable when the session expires behind an open modal", async () => {
    const page = (isExpired: boolean) => (
      <>
        <Modal isOpen disableAnimation>
          <ModalContent>
            <ModalBody>
              <input aria-label="Modal field" />
            </ModalBody>
          </ModalContent>
        </Modal>
        <SessionTimeoutWarning isExpired={isExpired} onLogin={jest.fn()} />
      </>
    );
    const { rerender } = render(page(false));
    screen.getByLabelText("Modal field").focus();
    rerender(page(true));
    // Let the modal's focus containment and its observer react.
    await act(async () => {
      await new Promise((resolve) => setTimeout(resolve, 50));
    });

    // getByRole ignores anything under aria-hidden.
    const login = screen.getByRole("button", { name: /log in again/i });
    expect(login).toHaveFocus();
  });
});
