/** @jest-environment jsdom */
/**
 * The dialog used to be remounted right after it opened. react-aria had already
 * marked the first copy as the visible one, so it hid the second copy from
 * screen readers for as long as the dialog stayed open.
 */
import React from "react";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { AddSourceMenu } from "../AddSourceMenu";
import { AIMenuOnboardingModal } from "../AIMenuOnboardingModal";

jest.mock("@/hooks/useInstance", () => ({
  useInstance: () => ({ isOff: () => false }),
}));
jest.mock("../../AIMenuOnboarding", () => ({
  __esModule: true,
  default: ({ initialTab }: { initialTab: string }) => (
    <input aria-label={`draft ${initialTab}`} defaultValue="" />
  ),
}));

function Harness() {
  const [tab, setTab] = React.useState<"pdf" | "wizard" | null>(null);
  return (
    <main>
      <AddSourceMenu
        tString={(key) => key}
        onAddCategory={() => {}}
        onAIWizard={() => setTab("wizard")}
        onPDFImport={() => setTab("pdf")}
      />
      <AIMenuOnboardingModal
        tString={(key) => key}
        isOpen={tab !== null}
        onClose={() => setTab(null)}
        businessId={1}
        currency="USD"
        onImportComplete={() => {}}
        initialTab={tab ?? "wizard"}
      />
    </main>
  );
}

// Lets react-aria's MutationObserver see whatever was added after opening.
const settle = () =>
  act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 50));
  });

async function openFromMenu(itemTestId: string) {
  await userEvent.click(screen.getByTestId("menu-import-trigger"));
  await userEvent.click(await screen.findByTestId(itemTestId));
  await settle();
}

describe("AIMenuOnboardingModal opened from the Import menu", () => {
  it.each(["menu-import-wizard", "menu-import-pdf"])(
    "is exposed to screen readers after %s",
    async (itemTestId) => {
      render(<Harness />);
      await openFromMenu(itemTestId);

      // getByRole ignores anything inside an aria-hidden container.
      const dialog = screen.getByRole("dialog");
      expect(dialog.closest('[aria-hidden="true"]')).toBeNull();
      expect(dialog.contains(document.activeElement)).toBe(true);
    },
  );

  it("closes with Escape and starts empty and exposed when reopened", async () => {
    render(<Harness />);
    await openFromMenu("menu-import-wizard");
    await userEvent.type(screen.getByLabelText("draft wizard"), "old text");

    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());

    await openFromMenu("menu-import-wizard");
    expect(screen.getByRole("dialog")).toBeTruthy();
    expect(screen.getByLabelText("draft wizard")).toHaveProperty("value", "");
  });

  it("takes focus when a screen reader activates the menu item", async () => {
    render(<Harness />);
    await userEvent.click(screen.getByTestId("menu-import-trigger"));
    const item = await screen.findByTestId("menu-import-wizard");
    // react-aria waits for running transitions before it moves focus after a
    // virtual click. The closing menu gives focus back to its trigger first.
    const transition = new Event("transitionrun", { bubbles: true });
    Object.assign(transition, { propertyName: "opacity" });
    act(() => void document.body.dispatchEvent(transition));
    // A click without pointer events is what assistive technology sends.
    act(() => item.click());
    await settle();

    const dialog = screen.getByRole("dialog");
    expect(dialog.contains(document.activeElement)).toBe(true);
    await userEvent.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });
});
