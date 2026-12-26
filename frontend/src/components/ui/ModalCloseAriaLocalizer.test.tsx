/**
 * F4: global observer rewrites dialog Close → Cerrar under es.
 * @jest-environment jsdom
 */
import React from "react";
import { act, render, waitFor } from "@testing-library/react";
import { ModalCloseAriaLocalizer } from "./ModalCloseAriaLocalizer";

let mockPath: string | null = null;
jest.mock("next/navigation", () => ({ usePathname: () => mockPath }));

const mockLocale = { current: "es" as string };

jest.mock("@/i18n/OperatorLocaleProvider", () => {
  const actual = jest.requireActual("@/i18n/OperatorLocaleProvider");
  return {
    ...actual,
    useSimpleLocale: () => ({
      locale: mockLocale.current,
      setLocale: jest.fn(),
    }),
  };
});

describe("F4 ModalCloseAriaLocalizer", () => {
  beforeEach(() => {
    mockLocale.current = "es";
    mockPath = null;
    document.body.innerHTML = "";
  });

  it("rewrites a dialog button with aria-label Close to Cerrar", async () => {
    // Simulate NextUI's hardcoded close control.
    const dialog = document.createElement("div");
    dialog.setAttribute("role", "dialog");
    const btn = document.createElement("button");
    btn.setAttribute("aria-label", "Close");
    dialog.appendChild(btn);
    document.body.appendChild(dialog);

    render(<ModalCloseAriaLocalizer />);

    await waitFor(() => {
      expect(btn.getAttribute("aria-label")).toBe("Cerrar");
    });
  });

  it("rewrites Close buttons added after mount (MutationObserver)", async () => {
    render(<ModalCloseAriaLocalizer />);

    const dialog = document.createElement("div");
    dialog.setAttribute("role", "dialog");
    const btn = document.createElement("button");
    btn.setAttribute("aria-label", "Close");
    dialog.appendChild(btn);
    document.body.appendChild(dialog);

    await waitFor(() => {
      expect(btn.getAttribute("aria-label")).toBe("Cerrar");
    });
  });

  it("rewrites Close to Cerrar after an in-app guest es-AR switch while operator locale stays en", async () => {
    mockLocale.current = "en";
    const dialog = document.createElement("div");
    dialog.setAttribute("role", "dialog");
    const btn = document.createElement("button");
    btn.setAttribute("aria-label", "Close");
    dialog.appendChild(btn);
    document.body.appendChild(dialog);

    render(<ModalCloseAriaLocalizer />);
    await new Promise((r) => setTimeout(r, 20));
    expect(btn.getAttribute("aria-label")).toBe("Close");

    await act(async () => {
      window.dispatchEvent(
        new CustomEvent("guestLanguageChange", {
          detail: { language: "es-AR", businessId: 1 },
        }),
      );
    });

    await waitFor(() => {
      expect(btn.getAttribute("aria-label")).toBe("Cerrar");
    });
  });

  const dialogWith = (name: string) => {
    const dialog = document.createElement("div");
    dialog.setAttribute("role", "dialog");
    const btn = document.createElement("button");
    btn.setAttribute("aria-label", name);
    dialog.appendChild(btn);
    document.body.appendChild(dialog);
    return btn;
  };

  it("speaks the language of a guest page without a cookie, not the dashboard's", async () => {
    mockPath = "/es/b/bistro";
    const btn = dialogWith("Close");
    render(<ModalCloseAriaLocalizer requestLocale="fr" />);
    await waitFor(() => expect(btn).toHaveAttribute("aria-label", "Fermer"));
  });

  it("keeps the operator's language on the dashboard", async () => {
    mockPath = "/business/1/dashboard";
    const btn = dialogWith("Close");
    render(<ModalCloseAriaLocalizer requestLocale="fr" />);
    await waitFor(() => expect(btn).toHaveAttribute("aria-label", "Cerrar"));
  });

  it("translates Dismiss where react-aria has no messages", async () => {
    mockPath = "/t/T1/menu";
    const btn = dialogWith("Dismiss");
    render(<ModalCloseAriaLocalizer requestLocale="vi" />);
    await waitFor(() => expect(btn).toHaveAttribute("aria-label", "Đóng"));
  });

  it("does not rewrite under en", async () => {
    mockLocale.current = "en";
    const dialog = document.createElement("div");
    dialog.setAttribute("role", "dialog");
    const btn = document.createElement("button");
    btn.setAttribute("aria-label", "Close");
    dialog.appendChild(btn);
    document.body.appendChild(dialog);

    render(<ModalCloseAriaLocalizer />);

    // Give the effect a tick; label must stay English.
    await new Promise((r) => setTimeout(r, 30));
    expect(btn.getAttribute("aria-label")).toBe("Close");
  });
});
