/** @jest-environment jsdom */
/**
 * The sanitization review is portalled to <body> while the AI import modal is
 * open. react-aria hides what is added outside the modal and pulls focus back
 * into it, so the review has to be marked as top layer.
 */
import React from "react";
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Modal, ModalBody, ModalContent } from "@nextui-org/react";
import type { ExtractedMenu } from "@/api/business";
import MenuReviewEditor from "../MenuReviewEditor";

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }),
  getTranslation: (key: string) => key,
}));

const mockImport = jest.fn();
jest.mock("@/api/business", () => ({
  importExtractedMenu: (...args: unknown[]) => mockImport(...args),
  regenerateMenuItemImage: jest.fn(),
}));

const extractedMenu: ExtractedMenu = {
  restaurant_name: "La Parrilla",
  currency: "USD",
  categories: [{ name: "Mains", items: [] }],
};

it("exposes the review and keeps focus in it while the import modal is open", async () => {
  mockImport.mockResolvedValue({
    requires_confirmation: true,
    sanitization: {
      dropped_allergens: 0,
      dropped_dietary_tags: 0,
      dropped_items: 0,
      dropped: [],
      retained: [],
    },
  });
  render(
    <Modal isOpen>
      <ModalContent>
        <ModalBody>
          <MenuReviewEditor
            businessId={7} currency="USD"
            extractedMenu={extractedMenu}
            onImport={jest.fn()}
            onCancel={jest.fn()}
          />
        </ModalBody>
      </ModalContent>
    </Modal>,
  );

  await userEvent.click(screen.getByRole("button", { name: /import$/i }));
  // Lets react-aria's MutationObserver and focus containment run.
  await act(async () => {
    await new Promise((resolve) => setTimeout(resolve, 50));
  });

  const review = screen.getByRole("alertdialog");
  expect(review.closest('[aria-hidden="true"]')).toBeNull();
  expect(review.contains(document.activeElement)).toBe(true);
});
