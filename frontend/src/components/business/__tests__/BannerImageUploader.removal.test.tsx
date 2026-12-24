/** @jest-environment jsdom */
import { act, render, screen, fireEvent } from "@testing-library/react";
import BannerImageUploader from "../BannerImageUploader";
import { uploadFile } from "@/api/uploads";

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));
jest.mock("@/contexts/ToastContext", () => ({
  useToast: () => ({ showSuccess: jest.fn(), showError: jest.fn() }),
}));
jest.mock("@/api/uploads", () => ({ uploadFile: jest.fn() }));

describe("BannerImageUploader — removal hygiene (INT-7) + a11y overlay (A11Y-14)", () => {
  it("removing a banner splices it out (no empty-string slot) and keeps the rest", () => {
    const onBannersChange = jest.fn();
    render(
      <BannerImageUploader
        bannerImages={["https://example.com/a.jpg", "https://example.com/b.jpg"]}
        onBannersChange={onBannersChange}
        businessId={1}
      />,
    );
    // The first filled slot's Remove control (aria-label resolves to the key).
    const removeButtons = screen.getAllByRole("button", { name: /buttons\.remove/i });
    fireEvent.click(removeButtons[0]);
    // Spliced, not blanked: ["b"], with NO empty strings.
    expect(onBannersChange).toHaveBeenCalledWith(["https://example.com/b.jpg"]);
    const arg = onBannersChange.mock.calls[0][0] as string[];
    expect(arg).not.toContain("");
    expect(arg.filter((x) => !x).length).toBe(0);
  });

  it("the Replace overlay is revealed on keyboard focus, not just hover (A11Y-14)", () => {
    const { container } = render(
      <BannerImageUploader
        bannerImages={["https://example.com/a.jpg"]}
        onBannersChange={jest.fn()}
        businessId={1}
      />,
    );
    const overlay = container.querySelector('[class*="group-hover:opacity-100"]');
    expect(overlay).not.toBeNull();
    expect(overlay!.className).toContain("group-focus-within:opacity-100");
    expect(overlay).toHaveClass("[@media(hover:none)]:opacity-100");
  });
});

describe("BannerImageUploader — one upload at a time", () => {
  it("locks the other slots while uploading and merges into the current list", async () => {
    let finish!: (v: { location: string }) => void;
    (uploadFile as jest.Mock).mockReturnValue(new Promise((r) => (finish = r)));
    const picker = document.createElement("input");
    const realCreate = document.createElement.bind(document);
    const spy = jest
      .spyOn(document, "createElement")
      .mockImplementation(((tag: string, o?: ElementCreationOptions) =>
        tag === "input" ? picker : realCreate(tag, o)) as typeof document.createElement);
    jest.spyOn(picker, "click").mockImplementation(() => {});

    const onChange = jest.fn();
    const { rerender } = render(
      <BannerImageUploader bannerImages={[]} onBannersChange={jest.fn()} businessId={1} />,
    );
    const slots = () => screen.getAllByRole("button", { name: /addBanner/ });
    fireEvent.click(slots()[1]);
    spy.mockRestore();
    Object.defineProperty(picker, "files", {
      value: [new File(["x"], "b.png", { type: "image/png" })],
    });
    act(() => {
      picker.onchange?.({ target: picker } as unknown as Event);
    });
    slots().forEach((slot) => expect(slot).toBeDisabled());

    rerender(
      <BannerImageUploader
        bannerImages={["https://example.com/a.jpg"]}
        onBannersChange={onChange}
        businessId={1}
      />,
    );
    await act(async () => finish({ location: "https://example.com/b.jpg" }));
    expect(onChange).toHaveBeenCalledWith([
      "https://example.com/a.jpg",
      "https://example.com/b.jpg",
    ]);
  });
});
