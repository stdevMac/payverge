/** @jest-environment jsdom */
import React from "react";
import { act, fireEvent, render } from "@testing-library/react";
import MultipleImageUpload from "../MultipleImageUpload";
import { uploadFile } from "@/api/uploads";

jest.mock("@/api/uploads", () => ({ uploadFile: jest.fn() }));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));

it("does not bring back an image removed while another one uploads", async () => {
  let finish!: (v: { location: string }) => void;
  (uploadFile as jest.Mock).mockReturnValue(new Promise((r) => (finish = r)));
  const onChange = jest.fn();
  const view = (images: string[]) => (
    <MultipleImageUpload images={images} onImagesChange={onChange} businessId={1} />
  );
  const { container, rerender } = render(view(["https://x/a.png", "https://x/b.png"]));
  fireEvent.change(container.querySelector('input[type="file"]')!, {
    target: { files: [new File(["x"], "c.png", { type: "image/png" })] },
  });
  rerender(view(["https://x/b.png"]));
  await act(async () => finish({ location: "https://x/c.png" }));

  expect(onChange).toHaveBeenCalledWith(["https://x/b.png", "https://x/c.png"]);
});
