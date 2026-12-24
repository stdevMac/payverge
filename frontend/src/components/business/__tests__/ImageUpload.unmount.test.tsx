/** @jest-environment jsdom */
import React from "react";
import { act, fireEvent, render } from "@testing-library/react";
import ImageUpload from "../ImageUpload";
import { uploadFile } from "@/api/uploads";

jest.mock("@/api/uploads", () => ({ uploadFile: jest.fn() }));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));

const upload = () => {
  let finish!: (v: { location: string }) => void;
  (uploadFile as jest.Mock).mockReturnValue(new Promise((r) => (finish = r)));
  const onImageUploaded = jest.fn();
  const view = render(<ImageUpload onImageUploaded={onImageUploaded} businessId={1} />);
  fireEvent.change(view.container.querySelector('input[type="file"]')!, {
    target: { files: [new File(["x"], "c.png", { type: "image/png" })] },
  });
  return { ...view, onImageUploaded, finish: () => act(async () => finish({ location: "https://x/c.png" })) };
};

it("reports the uploaded photo", async () => {
  const { onImageUploaded, finish } = upload();
  await finish();
  expect(onImageUploaded).toHaveBeenCalledWith("https://x/c.png");
});

it("drops the photo when its form is gone, as another entry may be open", async () => {
  const { onImageUploaded, finish, unmount } = upload();
  unmount();
  await finish();
  expect(onImageUploaded).not.toHaveBeenCalled();
});
