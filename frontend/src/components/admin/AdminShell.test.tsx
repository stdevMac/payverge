/** @jest-environment jsdom */

import { fireEvent, render, screen } from "@testing-library/react";
import { AdminShell } from "./AdminShell";

jest.mock("next/navigation", () => ({
  usePathname: () => "/admin",
}));
jest.mock("@/components/SimpleLanguageSwitcherLazy", () => ({
  __esModule: true,
  default: () => <div data-testid="admin-language-switcher" />,
}));

describe("AdminShell locale control", () => {
  it("renders an explicit language switcher in chromeless admin UI", () => {
    render(<AdminShell><p>content</p></AdminShell>);
    expect(screen.getByTestId("admin-language-switcher")).toBeInTheDocument();
  });
});

describe("AdminShell nav", () => {
  it("lists the instance sections and no billing console", () => {
    render(<AdminShell><p>content</p></AdminShell>);
    expect(screen.getAllByRole("link", { name: /Businesses/ }).length).toBeGreaterThan(0);
    expect(screen.getAllByRole("link", { name: /Plugins/ }).length).toBeGreaterThan(0);
    expect(screen.queryByRole("link", { name: /Stripe/ })).not.toBeInTheDocument();
  });
});

describe("AdminShell mobile sidebar", () => {
  it("is out of the tab order while closed and Escape returns to the toggle", () => {
    render(<AdminShell><p>content</p></AdminShell>);
    const sidebar = document.getElementById("admin-sidebar")!;
    const toggle = screen.getByRole("button", { name: "Open menu" });

    expect(sidebar).toHaveClass("invisible", "lg:visible");
    expect(toggle).toHaveAttribute("aria-expanded", "false");
    expect(toggle).toHaveAttribute("aria-controls", "admin-sidebar");

    fireEvent.click(toggle);
    expect(sidebar).not.toHaveClass("invisible");
    expect(toggle).toHaveAttribute("aria-expanded", "true");

    screen.getAllByRole("link", { name: /Businesses/ })[0].focus();
    fireEvent.keyDown(document.activeElement!, { key: "Escape" });
    expect(sidebar).toHaveClass("invisible");
    expect(toggle).toHaveFocus();
  });

  it("scrolls on a screen shorter than the menu", () => {
    render(<AdminShell><p>content</p></AdminShell>);
    expect(document.getElementById("admin-sidebar")).toHaveClass(
      "overflow-y-auto",
      "lg:overflow-visible",
    );
  });
});
