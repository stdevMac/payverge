/** @jest-environment jsdom */
import React from "react";
import { render, fireEvent, waitFor } from "@testing-library/react";

const mockUploadFile = jest.fn();
const mockShowSuccess = jest.fn();
const mockShowError = jest.fn();

jest.mock("@/api/uploads", () => ({
  uploadFile: (...a: unknown[]) => mockUploadFile(...a),
}));

jest.mock("@/contexts/ToastContext", () => ({
  useToast: () => ({ showSuccess: mockShowSuccess, showError: mockShowError }),
}));

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));

import GalleryImageUploader from "../GalleryImageUploader";

function imageFile(name: string) {
  return new File(["x"], name, { type: "image/png" });
}

beforeEach(() => jest.clearAllMocks());

it("keeps already-uploaded images when a later file in the batch fails (F12)", async () => {
  // First upload succeeds; second rejects.
  mockUploadFile
    .mockResolvedValueOnce({ location: "https://cdn/one.png" })
    .mockRejectedValueOnce(new Error("network blip"));

  const onImagesChange = jest.fn();

  const { container } = render(
    <GalleryImageUploader
      businessId={1}
      images={[]}
      onImagesChange={onImagesChange}
    />,
  );

  const input = container.querySelector(
    'input[type="file"]',
  ) as HTMLInputElement;

  fireEvent.change(input, {
    target: { files: [imageFile("one.png"), imageFile("two.png")] },
  });

  // The error for the failed file must surface.
  await waitFor(() => expect(mockShowError).toHaveBeenCalled());

  // The successfully-uploaded first image must NOT be discarded.
  await waitFor(() => expect(onImagesChange).toHaveBeenCalled());
  const applied = onImagesChange.mock.calls.at(-1)![0];
  expect(applied).toHaveLength(1);
  expect(applied[0].image_url).toBe("https://cdn/one.png");
});

it("keeps captions and removals made while an upload is running", async () => {
  let finish!: (v: { location: string }) => void;
  mockUploadFile.mockReturnValue(new Promise((r) => (finish = r)));
  const img = (id: number, caption: string) =>
    ({ id, business_id: 1, image_url: `https://cdn/${id}.png`, caption, display_order: 0 }) as never;
  const stale = jest.fn();
  const current = jest.fn();

  const { container, rerender } = render(
    <GalleryImageUploader businessId={1} images={[img(1, ""), img(-1, "")]} onImagesChange={stale} />,
  );
  fireEvent.change(container.querySelector('input[type="file"]')!, {
    target: { files: [imageFile("new.png")] },
  });
  await waitFor(() => expect(mockUploadFile).toHaveBeenCalled());
  rerender(
    <GalleryImageUploader businessId={1} images={[img(-1, "Terrace")]} onImagesChange={current} />,
  );
  finish({ location: "https://cdn/new.png" });

  await waitFor(() => expect(current).toHaveBeenCalled());
  const applied = current.mock.calls[0][0];
  expect(applied.map((i: { image_url: string }) => i.image_url)).toEqual([
    "https://cdn/-1.png",
    "https://cdn/new.png",
  ]);
  expect(applied[0].caption).toBe("Terrace");
  expect(applied[1]).toMatchObject({ id: -2, display_order: 1 });
  expect(stale).not.toHaveBeenCalled();
});
