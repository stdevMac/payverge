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

const pickPhoto = () => {
  const onChange = jest.fn();
  const finishUpload = jest.fn();
  const onUploadStart = jest.fn(() => finishUpload);
  const view = render(
    <MultipleImageUpload
      images={["https://x/a.png"]}
      onImagesChange={onChange}
      onUploadStart={onUploadStart}
      businessId={1}
    />,
  );
  fireEvent.change(view.container.querySelector('input[type="file"]')!, {
    target: { files: [new File(["x"], "c.png", { type: "image/png" })] },
  });
  expect(onUploadStart).toHaveBeenCalledTimes(1);
  return { ...view, onChange, finishUpload };
};

it("hands the photo to the form that started the upload, also after unmount", async () => {
  let finish!: (v: { location: string }) => void;
  (uploadFile as jest.Mock).mockReturnValue(new Promise((r) => (finish = r)));
  const { unmount, onChange, finishUpload } = pickPhoto();
  unmount();
  await act(async () => finish({ location: "https://x/c.png" }));

  expect(finishUpload.mock.calls).toEqual([["https://x/c.png"]]);
  expect(onChange).not.toHaveBeenCalled();
});

it("reports a failed upload, so that Save is enabled again", async () => {
  (uploadFile as jest.Mock).mockRejectedValue(new Error("down"));
  const { finishUpload } = pickPhoto();
  await act(async () => {});
  expect(finishUpload.mock.calls).toEqual([[null]]);
});

it("shows the photo buttons on touch screens and on keyboard focus", () => {
  const { getByLabelText } = pickPhoto();
  const overlay = getByLabelText("imageUpload.buttons.remove").parentElement!;
  expect(overlay).toHaveClass(
    "group-focus-within:opacity-100",
    "[@media(hover:none)]:opacity-100",
  );
});
