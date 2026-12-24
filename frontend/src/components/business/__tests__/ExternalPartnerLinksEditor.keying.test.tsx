/** @jest-environment jsdom */
import React from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";
import ExternalPartnerLinksEditor, {
  type ExternalPartnerLink,
} from "@/components/business/ExternalPartnerLinksEditor";

import { uploadFile } from "@/api/uploads";

jest.mock("@/api/uploads", () => ({ uploadFile: jest.fn() }));

const labels = {
  title: "Partners",
  description: "desc",
  addProvider: "Add",
  nameLabel: "Name",
  urlLabel: "URL",
  iconSourceLabel: "Icon source",
  sourcePredefined: "Predefined",
  sourceCustom: "Custom",
  providerLabel: "Provider",
  iconUrlLabel: "Icon URL",
  uploadIcon: "Upload",
  removeProvider: "Remove",
  maxReached: "Max {max}",
  nameRequired: "Name required",
  urlInvalid: "Bad URL",
  urlWrongProvider: "Not a {provider} link",
  urlHidden: "Hidden: use your {provider} page",
  iconRequired: "Icon required",
};

function Harness({ initial }: { initial: ExternalPartnerLink[] }) {
  const [links, setLinks] = React.useState(initial);
  return (
    <ExternalPartnerLinksEditor
      businessId={1}
      links={links}
      onChange={setLinks}
      labels={labels}
    />
  );
}

describe("ExternalPartnerLinksEditor — stable row keys", () => {
  it("keeps focus on the correct row after removing a middle row", () => {
    render(
      <Harness
        initial={[
          { name: "First", url: "https://a.test", provider_key: "p" },
          { name: "Second", url: "https://b.test", provider_key: "p" },
          { name: "Third", url: "https://c.test", provider_key: "p" },
        ]}
      />,
    );

    const rows = screen.getAllByLabelText("URL") as HTMLInputElement[];
    expect(rows).toHaveLength(3);
    expect(rows.map((r) => r.value)).toEqual([
      "https://a.test",
      "https://b.test",
      "https://c.test",
    ]);

    // Capture the THIRD row's actual DOM node before removal.
    const thirdRowNode = rows[2];

    // Remove the MIDDLE row.
    const removeButtons = screen.getAllByRole("button", { name: "Remove" });
    fireEvent.click(removeButtons[1]);

    const remaining = screen.getAllByLabelText("URL") as HTMLInputElement[];
    expect(remaining).toHaveLength(2);
    expect(remaining.map((r) => r.value)).toEqual([
      "https://a.test",
      "https://c.test",
    ]);

    // Stable keys preserve row identity: the SAME DOM node that held the third
    // row still holds it (now at index 1). With index keys React would reuse
    // the node at position 1 for "https://c.test" and discard thirdRowNode,
    // so transient UI state (focus / IME / upload target) would attach wrong.
    expect(remaining[1]).toBe(thirdRowNode);
    expect(remaining).not.toContain(rows[1]); // the removed middle node is gone
  });
});

describe("ExternalPartnerLinksEditor — edits during an icon upload", () => {
  it("patches only the icon of its own row, wherever that row is now", async () => {
    let finish!: (v: { location: string }) => void;
    (uploadFile as jest.Mock).mockReturnValue(new Promise((r) => (finish = r)));
    const { container } = render(
      <Harness
        initial={[
          { name: "First", url: "https://a.test", icon_url: "https://i/a.png" },
          { name: "Second", url: "https://b.test", icon_url: "https://i/b.png" },
          { name: "Third", url: "https://c.test", icon_url: "https://i/c.png" },
        ]}
      />,
    );
    fireEvent.click(screen.getAllByRole("button", { name: "Upload" })[1]);
    fireEvent.change(container.querySelector('input[type="file"]')!, {
      target: { files: [new File(["x"], "i.png", { type: "image/png" })] },
    });

    fireEvent.change(screen.getAllByLabelText("URL")[2], {
      target: { value: "https://edited.test" },
    });
    fireEvent.click(screen.getAllByRole("button", { name: "Remove" })[0]);
    await act(async () => finish({ location: "https://i/new.png" }));

    const values = (label: string) =>
      (screen.getAllByLabelText(label) as HTMLInputElement[]).map((i) => i.value);
    expect(values("URL")).toEqual(["https://b.test", "https://edited.test"]);
    expect(values("Icon URL")).toEqual(["https://i/new.png", "https://i/c.png"]);
  });
});
