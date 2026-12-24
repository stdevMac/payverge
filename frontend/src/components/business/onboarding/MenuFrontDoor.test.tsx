/** @jest-environment jsdom */
import React from "react";
import { render, screen, fireEvent } from "@testing-library/react";
import MenuFrontDoor from "./MenuFrontDoor";
import { parseInstanceInfo } from "@/lib/instance/instanceInfo";
import {
  resetInstanceCacheForTests,
  setInstanceForTests,
} from "@/hooks/useInstance";

afterEach(() => resetInstanceCacheForTests());

const copy: Record<string, string> = {
  "ai.emptyState.pdf.title": "Scan your menu",
  "ai.emptyState.pdf.description":
    "Photograph or upload your current menu — AI rebuilds it in minutes.",
  "ai.emptyState.wizard.title": "Describe it to AI",
  "ai.emptyState.wizard.description":
    "Tell us about your restaurant and AI will build your menu.",
  "ai.emptyState.paste.title": "Paste or type a list",
  "ai.emptyState.manual.title": "Build by hand",
  "ai.emptyState.manual.description": "Add categories and items yourself.",
  "ai.emptyState.badges.ai": "AI-assisted",
  "ai.emptyState.badges.manual": "Manual",
};

const tString = (key: string) => copy[key] ?? key;

describe("MenuFrontDoor", () => {
  it("renders the four tiles in scan → describe → paste → manual order", () => {
    render(<MenuFrontDoor tString={tString} onAddCategoryOpen={jest.fn()} />);
    const headings = screen
      .getAllByRole("heading", { level: 4 })
      .map((h) => h.textContent);
    expect(headings).toEqual([
      "Scan your menu",
      "Describe it to AI",
      "Paste or type a list",
      "Build by hand",
    ]);
  });

  it("labels the AI tiles as AI-assisted and the manual tile as manual", () => {
    render(<MenuFrontDoor tString={tString} onAddCategoryOpen={jest.fn()} />);
    expect(screen.getAllByText("AI-assisted")).toHaveLength(2);
    expect(screen.getByText("Manual")).toBeInTheDocument();
  });

  it("opens the AI feature directly from an AI tile", () => {
    const onOpenAIFeature = jest.fn();
    render(
      <MenuFrontDoor
        tString={tString}
        onAddCategoryOpen={jest.fn()}
        onOpenAIFeature={onOpenAIFeature}
      />,
    );
    fireEvent.click(screen.getByText("Scan your menu"));
    expect(onOpenAIFeature).toHaveBeenCalledWith("pdf");
  });

  it("calls onAddCategoryOpen for the manual tile", () => {
    const onAddCategoryOpen = jest.fn();
    render(
      <MenuFrontDoor tString={tString} onAddCategoryOpen={onAddCategoryOpen} />,
    );
    fireEvent.click(screen.getByText("Build by hand"));
    expect(onAddCategoryOpen).toHaveBeenCalled();
  });

  it("keeps the ways that need no AI, and says who can turn it on", () => {
    setInstanceForTests(
      parseInstanceInfo({ registration_mode: "invite", features: { ai: false } })!,
    );
    const onOpenAIFeature = jest.fn();
    render(
      <MenuFrontDoor
        tString={tString}
        onAddCategoryOpen={jest.fn()}
        onOpenAIFeature={onOpenAIFeature}
      />,
    );
    expect(screen.queryByText("Scan your menu")).not.toBeInTheDocument();
    expect(screen.queryByText("Describe it to AI")).not.toBeInTheDocument();
    expect(screen.getByText("Build by hand")).toBeInTheDocument();
    expect(screen.getByText("ai.emptyState.off")).toBeInTheDocument();
    fireEvent.click(screen.getByText("Paste or type a list"));
    expect(onOpenAIFeature).toHaveBeenCalledWith("paste");
  });
});
