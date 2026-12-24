/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import ExternalPartnerLinksEditor, {
  arePartnerLinksComplete,
  type ExternalPartnerLink,
} from "@/components/business/ExternalPartnerLinksEditor";
import { DELIVERY_PROVIDER_CATALOG } from "@/constants/providerCatalog";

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

let current: ExternalPartnerLink[] = [];
function Harness({
  initial,
  showErrors,
}: {
  initial: ExternalPartnerLink[];
  showErrors?: boolean;
}) {
  const [links, setLinks] = React.useState(initial);
  current = links;
  return (
    <ExternalPartnerLinksEditor
      businessId={1}
      links={links}
      onChange={setLinks}
      labels={labels}
      showErrors={showErrors}
    />
  );
}

const uber = {
  name: "Uber Eats",
  url: "https://ubereats.com/x",
  provider_key: "ubereats",
};

async function chooseIconSource(option: "Predefined" | "Custom") {
  await userEvent.click(screen.getByRole("button", { name: /Icon source/ }));
  await userEvent.click(await screen.findByRole("option", { name: option }));
}

describe("ExternalPartnerLinksEditor custom icon", () => {
  it("shows the icon URL and upload fields as soon as Custom is chosen", async () => {
    render(<Harness initial={[uber]} />);
    expect(screen.queryByLabelText("Icon URL")).toBeNull();

    await chooseIconSource("Custom");

    expect(screen.getByLabelText("Icon URL")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Upload" })).toBeInTheDocument();
  });

  it("stays on Custom while the icon URL is cleared, and can go back", async () => {
    const custom = { ...uber, provider_key: undefined, icon_url: "https://i.test/a.png" };
    render(<Harness initial={[custom]} />);
    fireEvent.change(screen.getByLabelText("Icon URL"), {
      target: { value: "" },
    });
    expect(screen.getByLabelText("Icon URL")).toBeInTheDocument();

    await chooseIconSource("Predefined");
    expect(screen.queryByLabelText("Icon URL")).toBeNull();
    expect(current[0].provider_key).toBeTruthy();
  });

  it("marks what is missing only when asked to", () => {
    const row = { name: " ", url: "ubereats", provider_key: undefined };
    const { rerender } = render(<Harness initial={[row]} />);
    expect(screen.queryByText("Name required")).toBeNull();
    rerender(<Harness initial={[row]} showErrors />);
    expect(screen.getByText("Name required")).toBeInTheDocument();
    expect(screen.getByText("Bad URL")).toBeInTheDocument();
    expect(screen.getByText("Icon required")).toBeInTheDocument();
  });
});

describe("ExternalPartnerLinksEditor provider host", () => {
  it("marks the URL of a row that links to another site", () => {
    const row = { ...uber, url: "https://bistro.test/order" };
    const { rerender } = render(<Harness initial={[row]} />);
    expect(screen.queryByText("Not a Uber Eats link")).toBeNull();
    rerender(<Harness initial={[row]} showErrors />);
    expect(screen.getByText("Not a Uber Eats link")).toBeInTheDocument();
    expect(screen.queryByText("Bad URL")).toBeNull();
  });
});

describe("links the storefront hides", () => {
  it.each(["https://www.ubereats.com", "https://ubereats.com/store/acme-demo"])(
    "says so for %s, without blocking the save",
    (url) => {
      const link = { ...uber, url };
      render(<Harness initial={[link]} />);
      expect(screen.getByText("Hidden: use your Uber Eats page")).toBeInTheDocument();
      expect(arePartnerLinksComplete([link])).toBe(true);
    },
  );

  it("says nothing for a venue page or a custom whole-site link", () => {
    render(
      <Harness
        initial={[uber, { name: "Order", url: "https://order.bistro.test", icon_url: "/media/a.png" }]}
      />,
    );
    expect(screen.queryByText(/^Hidden/)).toBeNull();
  });
});

describe("arePartnerLinksComplete", () => {
  it("leaves a provider of another surface to the backend, which drops it", () => {
    const row = { name: "Table", url: "https://bistro.test", provider_key: "resy" };
    expect(arePartnerLinksComplete([row])).toBe(false);
    expect(arePartnerLinksComplete([row], DELIVERY_PROVIDER_CATALOG)).toBe(true);
  });

  it.each<[string, ExternalPartnerLink, boolean]>([
    ["predefined", uber, true],
    ["new row", { name: "", url: "", provider_key: "ubereats" }, false],
    ["no icon source", { ...uber, provider_key: undefined }, false],
    [
      "uploaded icon",
      { ...uber, provider_key: undefined, icon_url: "/media/partner-icons/a.png" },
      true,
    ],
    ["provider subdomain", { ...uber, url: "https://WWW.UberEats.com:443/x" }, true],
    ["another site", { ...uber, url: "https://bistro.test/order" }, false],
    ["lookalike host", { ...uber, url: "https://notubereats.com/x" }, false],
    ["provider as a prefix", { ...uber, url: "https://ubereats.com.evil.test" }, false],
    [
      "another site with its own icon",
      { name: "Shop", url: "https://bistro.test", icon_url: "/media/a.png" },
      true,
    ],
    ["non-http link", { ...uber, url: "javascript:alert(1)" }, false],
  ])("%s", (_name, link, expected) => {
    expect(arePartnerLinksComplete([link])).toBe(expected);
  });
});

it("points at the limit when more links are loaded than a save accepts", () => {
  const six = Array.from({ length: 6 }, (_, i) => ({ ...uber, name: `P${i}` }));
  render(<Harness initial={six} />);
  expect(screen.getByRole("alert")).toHaveTextContent("Max 5");

  fireEvent.click(screen.getAllByRole("button", { name: "Remove" })[0]);
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
});
