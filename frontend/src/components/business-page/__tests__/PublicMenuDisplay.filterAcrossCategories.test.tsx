/** @jest-environment jsdom */
import { act, fireEvent, render, screen } from "@testing-library/react";
import PublicMenuDisplay from "../PublicMenuDisplay";

const t = (k: string) => k;
jest.mock("@/i18n/GuestTranslationProvider", () => ({
  useGuestTranslation: () => ({ t }),
}));

const dish = (id: string, name: string, dietary_tags: string[] = []) => ({
  id,
  name,
  description: "",
  price: 5,
  images: [],
  options: [],
  allergens: [],
  dietary_tags,
  is_available: true,
});

const props = {
  customUrl: "test",
  businessId: 1,
  businessName: "Test",
  categories: [
    { name: "Mains", description: "", items: [dish("b", "Jamón burger")] },
    {
      name: "Desserts",
      description: "",
      items: [dish("f", "Flan"), dish("s", "Sorbet", ["vegan"])],
    },
  ],
  loading: false,
  designSettings: { primary_color: "#1a6b6a", secondary_color: "#2a8b8a" },
  businessCurrencies: { default_currency: "USD", display_currency: "USD" },
};

const search = (value: string) => {
  fireEvent.change(screen.getByPlaceholderText("menu.search.placeholder"), {
    target: { value },
  });
  act(() => {
    jest.advanceTimersByTime(300);
  });
};
const tab = (name: string) => screen.getByRole("tab", { name });
const noResults = () => screen.queryByText("menu.search.noResultsTitle");

describe("PublicMenuDisplay search and dietary filters across categories", () => {
  beforeEach(() => {
    jest.useFakeTimers();
    render(<PublicMenuDisplay {...(props as any)} />);
  });
  afterEach(() => jest.useRealTimers());

  it("finds a dish of another category and returns to the guest's tab", () => {
    fireEvent.click(tab("Desserts"));
    search("jamon ");
    expect(screen.getByText("Jamón burger")).toBeInTheDocument();
    expect(tab("menu.allItems")).toHaveAttribute("aria-selected", "true");
    expect(screen.getByRole("tabpanel")).toHaveAttribute(
      "aria-labelledby",
      tab("menu.allItems").id,
    );

    search("");
    expect(tab("Desserts")).toHaveAttribute("aria-selected", "true");
    expect(screen.getByText("Flan")).toBeInTheDocument();
    expect(screen.queryByText("Jamón burger")).toBeNull();
  });

  it("applies a dietary filter to the whole menu, and a tab narrows it", () => {
    fireEvent.click(tab("Mains"));
    const vegan = screen.getByRole("button", { name: "menu.filters.vegan" });
    fireEvent.click(vegan);
    expect(screen.getByText("Sorbet")).toBeInTheDocument();
    expect(noResults()).toBeNull();

    fireEvent.click(tab("Mains"));
    expect(screen.queryByText("Sorbet")).toBeNull();
    expect(noResults()).toBeInTheDocument();
  });

  it("clears the search and the dietary filter from the empty message", () => {
    fireEvent.click(screen.getByRole("button", { name: "menu.filters.vegan" }));
    search("flan");
    expect(noResults()).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("menu-search-clear"));
    act(() => {
      jest.advanceTimersByTime(300);
    });
    expect(noResults()).toBeNull();
    expect(screen.getByText("Flan")).toBeInTheDocument();
    expect(screen.getByText("Jamón burger")).toBeInTheDocument();
  });
});
